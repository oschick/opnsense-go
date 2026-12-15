package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const gatewayRejected = `{"result":"failed","validations":{"route.gateway":"` + invalidGatewayMsg + `"}}`

func shrinkRetry(t *testing.T, wait time.Duration) {
	t.Helper()
	w := gatewayRetryWait
	gatewayRetryWait = wait
	t.Cleanup(func() { gatewayRetryWait = w })
}

func runSet(t *testing.T, ctx context.Context, handler func(call int32) string) (calls int32, err error) {
	t.Helper()
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(handler(atomic.AddInt32(&n, 1))))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(Options{Uri: srv.URL, APIKey: "k", APISecret: "s", MaxRetries: 1})
	_, err = set(c, ctx, ReqOpts{Monad: "route"}, &struct{}{}, "/x/add")
	return atomic.LoadInt32(&n), err
}

func TestSetRetriesGatewayValidationThenSucceeds(t *testing.T) {
	shrinkRetry(t, time.Millisecond)
	n, err := runSet(t, context.Background(), func(call int32) string {
		if call == 1 {
			return gatewayRejected
		}
		return `{"result":"saved","uuid":"u1"}`
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("calls = %d, want 2", n)
	}
}

func TestSetGivesUpAfterRetries(t *testing.T) {
	shrinkRetry(t, time.Millisecond)
	n, err := runSet(t, context.Background(), func(int32) string { return gatewayRejected })
	if err == nil || !strings.Contains(err.Error(), invalidGatewayMsg) {
		t.Fatalf("err = %v, want gateway validation error", err)
	}
	if want := int32(gatewayRetries + 1); n != want {
		t.Errorf("calls = %d, want %d", n, want)
	}
}

func TestSetRetriesGroupMemberNotInList(t *testing.T) {
	shrinkRetry(t, time.Millisecond)
	n, err := runSet(t, context.Background(), func(call int32) string {
		if call == 1 {
			return `{"result":"failed","validations":{"gateway_group.item":"Option [GW1] not in list."}}`
		}
		return `{"result":"saved","uuid":"u1"}`
	})
	if err != nil || n != 2 {
		t.Fatalf("n = %d, err = %v, want 2 calls and no error", n, err)
	}
}

func TestSetOtherValidationFailsImmediately(t *testing.T) {
	shrinkRetry(t, time.Millisecond)
	for name, body := range map[string]string{
		"other":  `{"result":"failed","validations":{"route.network":"bad"}}`,
		"mixed":  `{"result":"failed","validations":{"route.gateway":"` + invalidGatewayMsg + `","route.network":"bad"}}`,
		"noinfo": `{"result":"failed"}`,
	} {
		t.Run(name, func(t *testing.T) {
			n, err := runSet(t, context.Background(), func(int32) string { return body })
			if err == nil {
				t.Fatal("expected error")
			}
			if n != 1 {
				t.Errorf("calls = %d, want 1", n)
			}
		})
	}
}

func TestSetCancelDuringWaitReturnsPromptly(t *testing.T) {
	shrinkRetry(t, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan struct{}, 1)
	go func() { <-served; cancel() }()
	done := make(chan error, 1)
	var n int32
	go func() {
		var err error
		n, err = runSet(t, ctx, func(int32) string {
			select {
			case served <- struct{}{}:
			default:
			}
			return gatewayRejected
		})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if n != 1 {
			t.Errorf("calls = %d, want 1", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not return promptly")
	}
}

func TestOnlyInvalidGateway(t *testing.T) {
	for name, tc := range map[string]struct {
		v    map[string]interface{}
		want bool
	}{
		"string":         {map[string]interface{}{"route.gateway": invalidGatewayMsg}, true},
		"list":           {map[string]interface{}{"route.gateway": []interface{}{invalidGatewayMsg}}, true},
		"mixed list":     {map[string]interface{}{"route.gateway": []interface{}{invalidGatewayMsg, "bad"}}, false},
		"empty list":     {map[string]interface{}{"route.gateway": []interface{}{}}, false},
		"nil":            {nil, false},
		"group member":   {map[string]interface{}{"gateway_group.item": "Option [x] not in list."}, true},
		"group member 3": {map[string]interface{}{"gateway_group.item3": "Option [x] not in list."}, true},
		"other key":      {map[string]interface{}{"rule.interface": "Option [x] not in list."}, false},
		"mixed keys":     {map[string]interface{}{"gateway_group.item": "Option [x] not in list.", "gateway_group.name": "bad"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := onlyInvalidGateway(tc.v); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
