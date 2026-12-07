package wireguard

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

func TestClientServersRoundTrip(t *testing.T) {
	var posted map[string]map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/wireguard/client/getClient/abc":
			_, _ = io.WriteString(w, `{"client":{"name":"p","servers":{"s1":{"value":"srv1","selected":1},"s2":{"value":"srv2","selected":0},"s3":{"value":"srv3","selected":1}}}}`)
		case "/api/wireguard/client/setClient/abc":
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &posted); err != nil {
				t.Errorf("body is not a wrapped object: %v", err)
			}
			_, _ = io.WriteString(w, `{"result":"saved"}`)
		default:
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := &Controller{Api: api.NewClient(api.Options{Uri: srv.URL, MaxRetries: 1})}
	ctx := context.Background()

	got, err := c.GetClient(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Servers) != 2 || got.Servers[0] != "s1" || got.Servers[1] != "s3" {
		t.Fatalf("servers read as %v", got.Servers)
	}

	if err := c.UpdateClient(ctx, "abc", got); err != nil {
		t.Fatal(err)
	}
	if v := posted["client"]["servers"]; v != "s1,s3" {
		t.Fatalf("update posted servers %v, want s1,s3", v)
	}
}
