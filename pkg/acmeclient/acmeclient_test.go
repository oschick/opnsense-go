package acmeclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

// hiddenKeys are the derived and secret fields of the model; none may ever be sent.
var hiddenKeys = []string{"key", "statusCode", "statusLastUpdate", "certRefId", "lastUpdate"}

func newTestController(t *testing.T, handler http.HandlerFunc) *Controller {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &Controller{Api: api.NewClient(api.Options{Uri: srv.URL, MaxRetries: 1})}
}

// postedKeys records the keys of the posted monad object and answers add and reconfigure.
func postedKeys(t *testing.T, monad string, got *[]string, reconfigured *bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/acmeclient/service/reconfigure":
			*reconfigured = true
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		default:
			body, _ := io.ReadAll(r.Body)
			var wrapped map[string]map[string]any
			if err := json.Unmarshal(body, &wrapped); err != nil {
				t.Errorf("body is not a wrapped object: %v: %s", err, body)
			}
			for k := range wrapped[monad] {
				*got = append(*got, k)
			}
			sort.Strings(*got)
			_, _ = io.WriteString(w, `{"result":"saved","uuid":"11111111-1111-1111-1111-111111111111"}`)
		}
	}
}

func assertKeys(t *testing.T, got, want []string) {
	t.Helper()
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("posted keys\n got %v\nwant %v", got, want)
	}
	for _, k := range hiddenKeys {
		for _, g := range got {
			if g == k {
				t.Fatalf("hidden key %q was posted", k)
			}
		}
	}
}

func TestAddPostsOnlyMappedKeys(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		add  func(c *Controller) error
		want []string
	}{
		{"account", func(c *Controller) error { _, err := c.AddAccount(ctx, &Account{}); return err },
			[]string{"enabled", "name", "description", "email", "ca", "custom_ca", "eab_kid", "eab_hmac"}},
		{"validation", func(c *Controller) error { _, err := c.AddValidation(ctx, &Validation{}); return err },
			[]string{"enabled", "name", "description", "method", "http_service", "http_opn_autodiscovery", "http_opn_interface", "http_opn_ipaddresses"}},
		{"action", func(c *Controller) error { _, err := c.AddAction(ctx, &Action{}); return err },
			[]string{"enabled", "name", "description", "type"}},
		{"certificate", func(c *Controller) error { _, err := c.AddCertificate(ctx, &Certificate{}); return err },
			[]string{"enabled", "name", "description", "altNames", "account", "validationMethod", "restartActions", "keyLength", "autoRenewal", "renewInterval"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			var reconfigured bool
			c := newTestController(t, postedKeys(t, tc.name, &got, &reconfigured))
			if err := tc.add(c); err != nil {
				t.Fatal(err)
			}
			assertKeys(t, got, tc.want)
			if !reconfigured {
				t.Fatal("service was not reconfigured")
			}
		})
	}
}

func TestGetCertificateParsesRelations(t *testing.T) {
	c := newTestController(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/acmeclient/certificates/get/abc" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"certificate":{
			"enabled":"1","name":"fw.example.test","description":"","renewInterval":"60","autoRenewal":"1",
			"altNames":{"a.example.test":{"value":"a.example.test","selected":1},"b.example.test":{"value":"b.example.test","selected":1}},
			"account":{"acc-1":{"value":"main","selected":1},"acc-2":{"value":"other","selected":0}},
			"validationMethod":{"val-1":{"value":"http","selected":1}},
			"restartActions":{"act-1":{"value":"gui","selected":1}},
			"keyLength":{"key_2048":{"value":"2048 bit","selected":0},"key_ec256":{"value":"ec-256","selected":1}}}}`)
	})
	got, err := c.GetCertificate(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if got.Account.String() != "acc-1" || got.ValidationMethod.String() != "val-1" || got.KeyLength.String() != "key_ec256" {
		t.Fatalf("relations: %+v", got)
	}
	if got.AltNames.String() != "a.example.test,b.example.test" || got.RestartActions.String() != "act-1" {
		t.Fatalf("lists: %+v", got)
	}
}
