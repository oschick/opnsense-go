package ids

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

type call struct {
	method, path string
	body         []byte
}

// newFake answers each request path with the body in replies (or {"status":"OK"}) and records every call.
func newFake(t *testing.T, replies map[string]string, calls *[]call) *Controller {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, call{r.Method, r.URL.EscapedPath(), body})
		if reply, ok := replies[r.URL.EscapedPath()]; ok {
			_, _ = io.WriteString(w, reply)
			return
		}
		_, _ = io.WriteString(w, `{"status":"OK"}`)
	}))
	t.Cleanup(srv.Close)
	return &Controller{Api: api.NewClient(api.Options{Uri: srv.URL, MaxRetries: 1})}
}

func TestPolicyUsesPolicyMonadAndReconfigures(t *testing.T) {
	var calls []call
	c := newFake(t, map[string]string{
		"/api/ids/settings/addPolicy": `{"result":"saved","uuid":"11111111-1111-1111-1111-111111111111"}`,
		"/api/ids/settings/getPolicy/abc": `{"policy":{"enabled":"1","prio":"0",` +
			`"action":{"disable":{"value":"Disabled","selected":0},"alert":{"value":"Alert","selected":0},"drop":{"value":"Drop","selected":0}},` +
			`"rulesets":{"r-1":{"value":"emerging-scan.rules","selected":0}},` +
			`"content":{"classtype.trojan-activity":{"value":"trojan-activity","selected":1},"classtype.misc-activity":{"value":"misc-activity","selected":0},"classtype.domain-c2":{"value":"domain-c2","selected":1}},` +
			`"new_action":{"default":{"value":"Default","selected":0},"alert":{"value":"Alert","selected":1},"drop":{"value":"Drop","selected":0},"disable":{"value":"Disable","selected":0}},` +
			`"description":"high severity"}}`,
	}, &calls)
	ctx := context.Background()

	if _, err := c.AddPolicy(ctx, &Policy{Content: api.SelectedMapList{"classtype.trojan-activity", "classtype.domain-c2"}, NewAction: "alert"}); err != nil {
		t.Fatal(err)
	}
	var wrapped map[string]map[string]any
	if err := json.Unmarshal(calls[0].body, &wrapped); err != nil {
		t.Fatalf("body is not a wrapped object: %v", err)
	}
	var keys []string
	for k := range wrapped["policy"] {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if want := []string{"action", "content", "description", "enabled", "new_action", "prio", "rulesets"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("posted keys %v, want %v", keys, want)
	}
	if got := wrapped["policy"]["content"]; got != "classtype.domain-c2,classtype.trojan-activity" {
		t.Fatalf("content posted as %v", got)
	}
	if last := calls[len(calls)-1]; last.method != "POST" || last.path != "/api/ids/service/reconfigure" {
		t.Fatalf("reconfigure not called last: %+v", last)
	}

	got, err := c.GetPolicy(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled != "1" || got.Prio != "0" || len(got.Action) != 0 || len(got.Rulesets) != 0 ||
		got.Content.String() != "classtype.domain-c2,classtype.trojan-activity" || string(got.NewAction) != "alert" ||
		got.Description != "high severity" {
		t.Fatalf("got %+v", got)
	}
}

func TestListRulesets(t *testing.T) {
	var calls []call
	c := newFake(t, map[string]string{
		"/api/ids/settings/listRulesets": `{"total":2,"rowCount":2,"current":1,"rows":[` +
			`{"description":"ET open/botcc","filename":"botcc.rules","documentation_url":"","modified_local":null,"enabled":"0"},` +
			`{"description":"ET open/emerging-scan","filename":"emerging-scan.rules","documentation_url":"","modified_local":"2026/12/18 3:04","enabled":"1"}]}`,
	}, &calls)

	got, err := c.ListRulesets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Ruleset{
		"botcc.rules":         {Filename: "botcc.rules", Enabled: "0"},
		"emerging-scan.rules": {Filename: "emerging-scan.rules", Enabled: "1", ModifiedLocal: "2026/12/18 3:04"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if calls[0].method != "GET" {
		t.Fatalf("listRulesets sent as %s", calls[0].method)
	}
}

func TestListRulesetsRejectsATruncatedPage(t *testing.T) {
	var calls []call
	c := newFake(t, map[string]string{
		"/api/ids/settings/listRulesets": `{"total":3,"rows":[{"filename":"botcc.rules","enabled":"0"}]}`,
	}, &calls)
	if _, err := c.ListRulesets(context.Background()); err == nil || !strings.Contains(err.Error(), "1 of 3") {
		t.Fatalf("want a truncation error, got %v", err)
	}
}

func TestToggleRulesetsJoinsNamesWithLiteralCommas(t *testing.T) {
	var calls []call
	path := "/api/ids/settings/toggleRuleset/botcc.rules,emerging-scan.rules/1"
	c := newFake(t, map[string]string{path: `{"status":"1"}`}, &calls)

	if err := c.ToggleRulesets(context.Background(), []string{"botcc.rules", "emerging-scan.rules"}, true); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].method != "POST" || calls[0].path != path {
		t.Fatalf("calls %+v", calls)
	}
}

func TestToggleRulesetsErrorNamesTheUnknownFiles(t *testing.T) {
	var calls []call
	c := newFake(t, map[string]string{
		"/api/ids/settings/toggleRuleset/botcc.rules,nope.rules/0": `{"status":"error"}`,
		"/api/ids/settings/listRulesets":                           `{"total":1,"rows":[{"filename":"botcc.rules","enabled":"0"}]}`,
	}, &calls)

	err := c.ToggleRulesets(context.Background(), []string{"botcc.rules", "nope.rules"}, false)
	if err == nil || !strings.Contains(err.Error(), "nope.rules") || strings.Contains(err.Error(), "botcc") {
		t.Fatalf("want an error naming nope.rules only, got %v", err)
	}
}

func TestToggleRulesetsFailsOnAnUnexpectedStatus(t *testing.T) {
	var calls []call
	c := newFake(t, map[string]string{"/api/ids/settings/toggleRuleset/botcc.rules/1": `{"status":"none"}`}, &calls)
	if err := c.ToggleRulesets(context.Background(), []string{"botcc.rules"}, true); err == nil {
		t.Fatal("want an error for status none")
	}
}

func TestToggleRulesetsInput(t *testing.T) {
	var calls []call
	c := newFake(t, nil, &calls)
	ctx := context.Background()
	if err := c.ToggleRulesets(ctx, nil, true); err != nil || len(calls) != 0 {
		t.Fatalf("empty list must be a no-op, got %v, %d calls", err, len(calls))
	}
	if err := c.ToggleRulesets(ctx, []string{"a.rules,b.rules"}, true); err == nil || len(calls) != 0 {
		t.Fatalf("a comma in a name must be refused before any call, got %v, %d calls", err, len(calls))
	}
}

func TestUpdateRules(t *testing.T) {
	for reply, ok := range map[string]bool{
		`{"status":"OK\n\n"}`:         true,
		`{"status":"Execute error"}`:  false,
		`{"status":"template error"}`: false,
		`{"status":"failed"}`:         false,
	} {
		var calls []call
		c := newFake(t, map[string]string{"/api/ids/service/updateRules": reply}, &calls)
		err := c.UpdateRules(context.Background())
		if (err == nil) != ok {
			t.Fatalf("reply %s: got %v", reply, err)
		}
		if calls[0].method != "POST" {
			t.Fatalf("updateRules sent as %s", calls[0].method)
		}
	}
}

// Acceptance test against a live firewall: a disabled policy round trip and a ruleset toggle without a download.
// The content filter stays empty because its options come from downloaded rules.
func TestIDSAcceptance(t *testing.T) {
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

	policy := &Policy{Enabled: "0", Prio: "5", NewAction: "disable", Description: "opnsense-go acceptance test"}
	id, err := c.AddPolicy(ctx, policy)
	if err != nil {
		t.Fatalf("AddPolicy failed: %v", err)
	}
	defer func() {
		if err := c.DeletePolicy(ctx, id); err != nil {
			t.Errorf("DeletePolicy failed: %v", err)
		}
	}()
	got, err := c.GetPolicy(ctx, id)
	if err != nil || got.Enabled != "0" || got.Prio != "5" || string(got.NewAction) != "disable" {
		t.Fatalf("round trip mismatch: %+v, %v", got, err)
	}
	policy.Prio = "6"
	if err := c.UpdatePolicy(ctx, id, policy); err != nil {
		t.Fatalf("UpdatePolicy failed: %v", err)
	}

	const file = "emerging-scan.rules"
	before, err := c.ListRulesets(ctx)
	if err != nil {
		t.Fatalf("ListRulesets failed: %v", err)
	}
	if _, ok := before[file]; !ok {
		t.Fatalf("%s not installable", file)
	}
	if err := c.ToggleRulesets(ctx, []string{file}, true); err != nil {
		t.Fatalf("ToggleRulesets failed: %v", err)
	}
	defer func() {
		if err := c.ToggleRulesets(ctx, []string{file}, before[file].Enabled == "1"); err != nil {
			t.Errorf("restoring %s failed: %v", file, err)
		}
	}()
	after, err := c.ListRulesets(ctx)
	if err != nil || after[file].Enabled != "1" {
		t.Fatalf("%s not enabled: %+v, %v", file, after[file], err)
	}
	if err := c.ToggleRulesets(ctx, []string{file, "opnsense-go-no-such.rules"}, true); err == nil ||
		!strings.Contains(err.Error(), "opnsense-go-no-such.rules") {
		t.Fatalf("want an error naming the unknown ruleset, got %v", err)
	}
}
