package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const gatewayRejected = `{"result":"failed","validations":{"route.gateway":"` + invalidGatewayMsg + `"}}`

func shrinkRetry(t *testing.T, wait, deadline time.Duration) {
	t.Helper()
	w, d := gatewayRetryWait, gatewayRetryDeadline
	gatewayRetryWait, gatewayRetryDeadline = wait, deadline
	t.Cleanup(func() { gatewayRetryWait, gatewayRetryDeadline = w, d })
}

func runSet(t *testing.T, ctx context.Context, handler func(call int32) string) (calls *int32, err error) {
	t.Helper()
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(handler(atomic.AddInt32(&n, 1))))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(Options{Uri: srv.URL, APIKey: "k", APISecret: "s", MaxRetries: 1})
	_, err = set(c, ctx, ReqOpts{Monad: "route"}, &struct{}{}, "/x/add")
	return &n, err
}

func TestSetRetriesGatewayValidationThenSucceeds(t *testing.T) {
	shrinkRetry(t, time.Millisecond, time.Second)
	n, err := runSet(t, context.Background(), func(call int32) string {
		if call == 1 {
			return gatewayRejected
		}
		return `{"result":"saved","uuid":"u1"}`
	})
	if err != nil {
		t.Fatal(err)
	}
	if *n != 2 {
		t.Errorf("calls = %d, want 2", *n)
	}
}

func TestSetGivesUpAfterDeadline(t *testing.T) {
	shrinkRetry(t, 5*time.Millisecond, 30*time.Millisecond)
	n, err := runSet(t, context.Background(), func(int32) string { return gatewayRejected })
	if err == nil || !strings.Contains(err.Error(), invalidGatewayMsg) {
		t.Fatalf("err = %v, want gateway validation error", err)
	}
	if *n < 2 || *n > 7 {
		t.Errorf("calls = %d, want a bounded number of retries", *n)
	}
}

func TestSetOtherValidationFailsImmediately(t *testing.T) {
	shrinkRetry(t, time.Millisecond, time.Second)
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
			if *n != 1 {
				t.Errorf("calls = %d, want 1", *n)
			}
		})
	}
}

func TestSetCancelDuringWaitReturnsPromptly(t *testing.T) {
	shrinkRetry(t, time.Hour, 2*time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	n, err := runSet(t, ctx, func(int32) string { return gatewayRejected })
	if err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("did not return promptly")
	}
	if *n != 1 {
		t.Errorf("calls = %d, want 1", *n)
	}
}
