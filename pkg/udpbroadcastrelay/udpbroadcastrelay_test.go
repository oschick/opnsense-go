package udpbroadcastrelay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
	"github.com/browningluke/opnsense-go/pkg/errs"
)

func newTestController(t *testing.T, h http.HandlerFunc) *Controller {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Controller{Api: api.NewClient(api.Options{Uri: srv.URL, MaxRetries: 1})}
}

func TestRelayWritesAnswerOKAndLookUpTheUUID(t *testing.T) {
	var paths []string
	var posted map[string]map[string]any
	c := newTestController(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/udpbroadcastrelay/settings/addRelay", "/api/udpbroadcastrelay/settings/setRelay/abc":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &posted)
			_, _ = io.WriteString(w, `{"result":"OK","function":"reload"}`)
		case "/api/udpbroadcastrelay/settings/delRelay/abc":
			_, _ = io.WriteString(w, `{"result":"OK","function":"reload"}`)
		case "/api/udpbroadcastrelay/settings/searchRelay":
			_, _ = io.WriteString(w, `{"rows":[{"uuid":"other","InstanceID":"2"},{"uuid":"abc","InstanceID":"1","status":0}],"rowCount":2}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	})
	ctx := context.Background()
	relay := &Relay{
		Enabled:          "0",
		Interfaces:       api.SelectedMapList{"opt3", "lan"},
		MulticastAddress: api.SelectedMapList{"239.255.255.250"},
		ListenPort:       "1900",
		InstanceID:       "1",
		RevertTTL:        "0",
	}

	id, err := c.AddRelay(ctx, relay)
	if err != nil || id != "abc" {
		t.Fatalf("AddRelay: %q, %v", id, err)
	}
	r := posted["udpbroadcastrelay"]
	if r["interfaces"] != "lan,opt3" || r["multicastaddress"] != "239.255.255.250" || r["InstanceID"] != "1" || r["RevertTTL"] != "0" || r["listenport"] != "1900" {
		t.Fatalf("posted %v", r)
	}
	if err := c.UpdateRelay(ctx, "abc", relay); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteRelay(ctx, "abc"); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if p == "/api/udpbroadcastrelay/service/reconfigure" {
			t.Fatalf("the service has no reconfigure action: %v", paths)
		}
	}
}

func TestRelayWriteFailures(t *testing.T) {
	c := newTestController(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/udpbroadcastrelay/settings/addRelay":
			_, _ = io.WriteString(w, `{"result":"failed","validations":{"udpbroadcastrelay.listenport":"Listen Port already in use."}}`)
		case "/api/udpbroadcastrelay/settings/delRelay/gone":
			_, _ = io.WriteString(w, `{"result":"not found"}`)
		case "/api/udpbroadcastrelay/settings/searchRelay":
			_, _ = io.WriteString(w, `{"rows":[]}`)
		default:
			_, _ = io.WriteString(w, `{"result":"OK"}`)
		}
	})
	ctx := context.Background()

	if _, err := c.AddRelay(ctx, &Relay{InstanceID: "1"}); err == nil {
		t.Fatal("validation failure must be an error")
	}
	var nf *errs.NotFoundError
	if err := c.DeleteRelay(ctx, "gone"); !errors.As(err, &nf) {
		t.Fatalf("want not found, got %v", err)
	}
	// Reload succeeded but the relay is not listed afterwards.
	if _, err := c.AddRelay(ctx, &Relay{InstanceID: "9"}); err == nil {
		t.Fatal("missing relay after add must be an error")
	}
}

func TestGetRelayDecodesOptionMaps(t *testing.T) {
	c := newTestController(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/udpbroadcastrelay/settings/getRelay/abc":
			_, _ = io.WriteString(w, `{"udpbroadcastrelay":{"enabled":"1",
				"interfaces":{"lan":{"value":"LAN","selected":1},"opt3":{"value":"Media","selected":1},"wan":{"value":"WAN","selected":0}},
				"multicastaddress":{"239.255.255.250":{"value":"239.255.255.250","selected":1}},
				"sourceaddress":"","listenport":"1900","InstanceID":"1","RevertTTL":"0","description":"SSDPDiscovery"}}`)
		default:
			// An unknown UUID answers an empty list.
			_, _ = io.WriteString(w, `[]`)
		}
	})
	ctx := context.Background()

	got, err := c.GetRelay(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled != "1" || got.Interfaces.String() != "lan,opt3" || got.MulticastAddress.String() != "239.255.255.250" ||
		got.ListenPort != "1900" || got.InstanceID != "1" || got.Description != "SSDPDiscovery" {
		t.Fatalf("got %+v", got)
	}
	var nf *errs.NotFoundError
	if _, err := c.GetRelay(ctx, "unknown"); !errors.As(err, &nf) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestAddRelayAfterFailedReloadReturnsUUIDAndError(t *testing.T) {
	rows := `{"rows":[{"uuid":"abc","InstanceID":"1"}]}`
	c := newTestController(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/udpbroadcastrelay/settings/searchRelay" {
			_, _ = io.WriteString(w, rows)
			return
		}
		_, _ = io.WriteString(w, `{"result":"failed","function":"reload"}`)
	})
	id, err := c.AddRelay(context.Background(), &Relay{InstanceID: "1"})
	if id != "abc" || err == nil {
		t.Fatalf("want the stored UUID with an error, got %q, %v", id, err)
	}

	rows = `{"rows":[{"uuid":"abc","InstanceID":"1"},{"uuid":"def","InstanceID":"1"}]}`
	if id, err := c.AddRelay(context.Background(), &Relay{InstanceID: "1"}); id != "" || err == nil {
		t.Fatalf("ambiguous match must be an error without a UUID, got %q, %v", id, err)
	}
}

// Acceptance test against a live firewall with os-udpbroadcastrelay installed; the relay stays disabled.
func TestRelayAcceptance(t *testing.T) {
	if os.Getenv("OPNSENSE_URI") == "" {
		t.Skip("OPNSENSE_URI not set")
	}
	c := Controller{Api: api.NewClient(api.Options{
		Uri:           os.Getenv("OPNSENSE_URI"),
		APIKey:        os.Getenv("OPNSENSE_API_KEY"),
		APISecret:     os.Getenv("OPNSENSE_API_SECRET"),
		AllowInsecure: true,
		MaxBackoff:    30,
		MinBackoff:    1,
		MaxRetries:    4,
	})}
	ctx := context.Background()

	relay := &Relay{
		Enabled:          "0",
		Interfaces:       api.SelectedMapList{"lan", "wan"},
		MulticastAddress: api.SelectedMapList{"239.255.255.250"},
		ListenPort:       "1900",
		InstanceID:       "61",
		RevertTTL:        "0",
		Description:      "opnsense-go acceptance test",
	}
	id, err := c.AddRelay(ctx, relay)
	if err != nil {
		t.Fatalf("AddRelay failed: %v", err)
	}
	defer func() {
		if err := c.DeleteRelay(ctx, id); err != nil {
			t.Errorf("DeleteRelay failed: %v", err)
		}
	}()

	got, err := c.GetRelay(ctx, id)
	if err != nil {
		t.Fatalf("GetRelay failed: %v", err)
	}
	if got.Enabled != "0" || got.Interfaces.String() != "lan,wan" || got.MulticastAddress.String() != "239.255.255.250" || got.InstanceID != "61" {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	relay.Description = "opnsense-go acceptance test updated"
	if err := c.UpdateRelay(ctx, id, relay); err != nil {
		t.Fatalf("UpdateRelay failed: %v", err)
	}
	got, err = c.GetRelay(ctx, id)
	if err != nil || got.Description != relay.Description {
		t.Fatalf("update read-back mismatch: %+v, %v", got, err)
	}
}
