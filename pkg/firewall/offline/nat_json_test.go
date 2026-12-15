// Package offline holds firewall tests that need no live OPNsense; the parent package's
// TestMain exits before running any test when the OPNSENSE_* variables are unset.
package offline

import (
	"encoding/json"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/firewall"
)

func TestNATStaticNATPortJSON(t *testing.T) {
	out, err := json.Marshal(&firewall.NAT{StaticNATPort: "1"})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m["staticnatport"] != "1" {
		t.Errorf("staticnatport = %v, want \"1\"", m["staticnatport"])
	}

	var n firewall.NAT
	if err := json.Unmarshal([]byte(`{"staticnatport":"1"}`), &n); err != nil {
		t.Fatal(err)
	}
	if n.StaticNATPort != "1" {
		t.Errorf("StaticNATPort = %q, want \"1\"", n.StaticNATPort)
	}
}
