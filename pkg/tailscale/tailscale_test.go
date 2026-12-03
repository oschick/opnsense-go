package tailscale

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

func TestSubnetUsesSubnet4MonadAndReconfigures(t *testing.T) {
	var keys []string
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/tailscale/settings/addSubnet":
			body, _ := io.ReadAll(r.Body)
			var wrapped map[string]map[string]any
			if err := json.Unmarshal(body, &wrapped); err != nil {
				t.Errorf("body is not a wrapped object: %v", err)
			}
			for k := range wrapped["subnet4"] {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			_, _ = io.WriteString(w, `{"result":"saved","uuid":"11111111-1111-1111-1111-111111111111"}`)
		case "/api/tailscale/settings/getSubnet/abc":
			_, _ = io.WriteString(w, `{"subnet4":{"subnet":"192.0.2.0/24","description":"test"}}`)
		default:
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		}
	}))
	defer srv.Close()
	c := &Controller{Api: api.NewClient(api.Options{Uri: srv.URL, MaxRetries: 1})}
	ctx := context.Background()

	if _, err := c.AddSubnet(ctx, &Subnet{}); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] != "description" || keys[1] != "subnet" {
		t.Fatalf("posted keys %v", keys)
	}
	if paths[len(paths)-1] != "/api/tailscale/service/reconfigure" {
		t.Fatalf("reconfigure not called last: %v", paths)
	}
	got, err := c.GetSubnet(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if got.Subnet != "192.0.2.0/24" || got.Description != "test" {
		t.Fatalf("got %+v", got)
	}
}
