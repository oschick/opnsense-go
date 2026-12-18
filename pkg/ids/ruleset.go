package ids

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/browningluke/opnsense-go/pkg/api"
)

// Rulesets are not ArrayField items with UUIDs: core keeps files.file entries keyed by filename and lists the
// installable ones from the rule metadata (scripts/suricata/metadata/rules/*.xml). SettingsController.php and
// ServiceController.php, stable/26.7; identical on master (the 27.1 line). See schema/ids.yml.

const (
	listRulesetsEndpoint  = "/ids/settings/listRulesets"
	toggleRulesetEndpoint = "/ids/settings/toggleRuleset"
	updateRulesEndpoint   = "/ids/service/updateRules"
)

// Ruleset is one installable ruleset. ModifiedLocal is the time of the downloaded file, empty while none is on disk.
type Ruleset struct {
	Filename      string `json:"filename"`
	Enabled       string `json:"enabled"`
	ModifiedLocal string `json:"modified_local"`
}

type rulesetList struct {
	Total int       `json:"total"`
	Rows  []Ruleset `json:"rows"`
}

type statusResult struct {
	Status string `json:"status"`
}

// ListRulesets returns every installable ruleset keyed by filename. listRulesets pages with a default of 9999 rows;
// a truncated page is an error rather than a silently shorter list.
func (c *Controller) ListRulesets(ctx context.Context) (map[string]Ruleset, error) {
	res, err := api.Call(c.Client(), ctx, api.RPCOpts{BaseEndpoint: listRulesetsEndpoint, Method: "GET"}, &rulesetList{})
	if err != nil {
		return nil, fmt.Errorf("listRulesets call failed: %w", err)
	}
	if res.Total != len(res.Rows) {
		return nil, fmt.Errorf("listRulesets returned %d of %d rulesets", len(res.Rows), res.Total)
	}
	out := make(map[string]Ruleset, len(res.Rows))
	for _, r := range res.Rows {
		out[r.Filename] = r
	}
	return out, nil
}

// ToggleRulesets sets enabled on the named rulesets in one toggleRuleset call; it saves the configuration and
// downloads nothing (see UpdateRules). Core answers a single status: the new state, or "error" when any name is not
// an installable ruleset. Core still saves the names it knows in that case, so the error lists the unknown names.
func (c *Controller) ToggleRulesets(ctx context.Context, filenames []string, enabled bool) error {
	if len(filenames) == 0 {
		return nil
	}
	escaped := make([]string, len(filenames))
	for i, f := range filenames {
		if f == "" || strings.Contains(f, ",") {
			return fmt.Errorf("invalid ruleset filename %q", f)
		}
		// Core splits the path parameter on literal commas, so each name is escaped on its own.
		escaped[i] = url.PathEscape(f)
	}
	want := "0"
	if enabled {
		want = "1"
	}
	opts := api.RPCOpts{
		BaseEndpoint: toggleRulesetEndpoint + "/" + strings.Join(escaped, ",") + "/" + want,
		Method:       "POST",
	}
	res, err := api.Call(c.Client(), ctx, opts, &statusResult{})
	if err != nil {
		return fmt.Errorf("toggleRuleset call failed: %w", err)
	}
	if res.Status == want {
		return nil
	}
	if res.Status == "error" {
		if known, listErr := c.ListRulesets(ctx); listErr == nil {
			var unknown []string
			for _, f := range filenames {
				if _, ok := known[f]; !ok {
					unknown = append(unknown, f)
				}
			}
			if len(unknown) > 0 {
				sort.Strings(unknown)
				return fmt.Errorf("toggleRuleset: not installable rulesets: %s", strings.Join(unknown, ", "))
			}
		}
	}
	return fmt.Errorf("toggleRuleset returned status %q, want %q", res.Status, want)
}

// UpdateRules runs core's rule download (configd "ids update": download, install, Suricata reload) and waits for it.
// Core answers the configd output, "OK" once the script chain exits 0. A failed download of a single file does not
// fail the script (the downloader only logs it); compare ListRulesets' ModifiedLocal to find files that are missing.
func (c *Controller) UpdateRules(ctx context.Context) error {
	res, err := api.Call(c.Client(), ctx, api.RPCOpts{BaseEndpoint: updateRulesEndpoint, Method: "POST"}, &statusResult{})
	if err != nil {
		return fmt.Errorf("updateRules call failed: %w", err)
	}
	if status := strings.TrimSpace(res.Status); status != "OK" {
		return fmt.Errorf("updateRules failed. status: %s", status)
	}
	return nil
}
