package dhcrelay

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

func TestRelayWireFormatAndReconfigure(t *testing.T) {
	var paths []string
	var posted map[string]map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/dhcrelay/settings/addRelay":
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &posted); err != nil {
				t.Errorf("body is not a wrapped object: %v", err)
			}
			_, _ = io.WriteString(w, `{"result":"saved","uuid":"11111111-1111-1111-1111-111111111111"}`)
		case "/api/dhcrelay/settings/getRelay/abc":
			_, _ = io.WriteString(w, `{"relay":{"enabled":"1",
				"interface":{"lan":{"value":"LAN","selected":1},"wan":{"value":"WAN","selected":0}},
				"destination":{"2222":{"value":"Technitium","selected":1}},
				"agent_info":"0","circuit_id":"","remote_id":"",
				"carp_depend_on":{"":{"value":"None","selected":1}}}}`)
		case "/api/dhcrelay/settings/getDest/abc":
			_, _ = io.WriteString(w, `{"destination":{"name":"Technitium","server":{"192.0.2.1":{"value":"192.0.2.1","selected":1},"192.0.2.2":{"value":"192.0.2.2","selected":1}}}}`)
		default:
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		}
	}))
	defer srv.Close()
	c := &Controller{Api: api.NewClient(api.Options{Uri: srv.URL, MaxRetries: 1})}
	ctx := context.Background()

	id, err := c.AddRelay(ctx, &Relay{
		Enabled:     "0",
		Interface:   api.SelectedMap("lan"),
		Destination: api.SelectedMap("2222"),
		AgentInfo:   "0",
	})
	if err != nil || id != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("AddRelay: %q, %v", id, err)
	}
	relay := posted["relay"]
	if relay["interface"] != "lan" || relay["destination"] != "2222" || relay["enabled"] != "0" || relay["carp_depend_on"] != "" {
		t.Fatalf("posted %v", relay)
	}
	if paths[len(paths)-1] != "/api/dhcrelay/service/reconfigure" {
		t.Fatalf("reconfigure not called last: %v", paths)
	}

	got, err := c.GetRelay(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if got.Interface.String() != "lan" || got.Destination.String() != "2222" || got.CarpDependOn.String() != "" || got.Enabled != "1" {
		t.Fatalf("got %+v", got)
	}

	dest, err := c.GetDestination(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if dest.Name != "Technitium" || len(dest.Servers) != 2 || dest.Servers[0] != "192.0.2.1" || dest.Servers[1] != "192.0.2.2" {
		t.Fatalf("got %+v", dest)
	}
}

func TestDestinationWritesReconfigure(t *testing.T) {
	var paths []string
	var posted map[string]map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/dhcrelay/settings/addDest", "/api/dhcrelay/settings/setDest/abc":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &posted)
			_, _ = io.WriteString(w, `{"result":"saved","uuid":"abc"}`)
		case "/api/dhcrelay/settings/delDest/abc":
			_, _ = io.WriteString(w, `{"result":"deleted"}`)
		default:
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		}
	}))
	defer srv.Close()
	c := &Controller{Api: api.NewClient(api.Options{Uri: srv.URL, MaxRetries: 1})}
	ctx := context.Background()

	dest := &Destination{Name: "Technitium", Servers: api.SelectedMapList{"192.0.2.2", "192.0.2.1"}}
	if _, err := c.AddDestination(ctx, dest); err != nil {
		t.Fatal(err)
	}
	if posted["destination"]["server"] != "192.0.2.1,192.0.2.2" {
		t.Fatalf("posted %v", posted)
	}
	if err := c.UpdateDestination(ctx, "abc", dest); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDestination(ctx, "abc"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/api/dhcrelay/settings/addDest", "/api/dhcrelay/service/reconfigure",
		"/api/dhcrelay/settings/setDest/abc", "/api/dhcrelay/service/reconfigure",
		"/api/dhcrelay/settings/delDest/abc", "/api/dhcrelay/service/reconfigure",
	}
	if len(paths) != len(want) {
		t.Fatalf("paths %v", paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("paths %v", paths)
		}
	}
}

// Acceptance test against a live firewall; the relay stays disabled so it never serves DHCP.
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

	destID, err := c.AddDestination(ctx, &Destination{Name: "opnsense_go_test", Servers: api.SelectedMapList{"192.0.2.10"}})
	if err != nil {
		t.Fatalf("AddDestination failed: %v", err)
	}
	defer func() {
		if err := c.DeleteDestination(ctx, destID); err != nil {
			t.Errorf("DeleteDestination failed: %v", err)
		}
	}()

	relay := &Relay{
		Enabled:     "0",
		Interface:   api.SelectedMap("lan"),
		Destination: api.SelectedMap(destID),
		AgentInfo:   "0",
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
	if got.Interface.String() != "lan" || got.Destination.String() != destID || got.Enabled != "0" {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	relay.CircuitID = "opnsense-go"
	if err := c.UpdateRelay(ctx, id, relay); err != nil {
		t.Fatalf("UpdateRelay failed: %v", err)
	}
	got, err = c.GetRelay(ctx, id)
	if err != nil || got.CircuitID != "opnsense-go" {
		t.Fatalf("update read-back mismatch: %+v, %v", got, err)
	}

	dest, err := c.GetDestination(ctx, destID)
	if err != nil || len(dest.Servers) != 1 || dest.Servers[0] != "192.0.2.10" {
		t.Fatalf("destination read-back mismatch: %+v, %v", dest, err)
	}
}
