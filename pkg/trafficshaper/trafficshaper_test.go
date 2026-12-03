package trafficshaper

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

func newFake(t *testing.T, wrapper, addPath, getPath, getBody string, keys *[]string, paths *[]string) *Controller {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, r.URL.Path)
		switch r.URL.Path {
		case addPath:
			body, _ := io.ReadAll(r.Body)
			var wrapped map[string]map[string]any
			if err := json.Unmarshal(body, &wrapped); err != nil {
				t.Errorf("body is not a wrapped object: %v", err)
			}
			for k := range wrapped[wrapper] {
				*keys = append(*keys, k)
			}
			sort.Strings(*keys)
			_, _ = io.WriteString(w, `{"result":"saved","uuid":"11111111-1111-1111-1111-111111111111"}`)
		case getPath:
			_, _ = io.WriteString(w, getBody)
		default:
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return &Controller{Api: api.NewClient(api.Options{Uri: srv.URL, MaxRetries: 1})}
}

func TestPipeUsesPipeMonadAndReconfigures(t *testing.T) {
	var keys, paths []string
	c := newFake(t, "pipe", "/api/trafficshaper/settings/addPipe", "/api/trafficshaper/settings/getPipe/abc",
		`{"pipe":{"number":"7","enabled":"1","bandwidth":"100","bandwidthMetric":{"Mbit":{"value":"Mbit/s","selected":1},"Kbit":{"value":"kbit/s","selected":0}},"queue":"","mask":{"none":{"value":"(none)","selected":1}},"scheduler":{"":{"value":"Weighted Fair Queueing","selected":0},"fq_codel":{"value":"FlowQueue-CoDel","selected":1}},"description":"wan"}}`,
		&keys, &paths)
	ctx := context.Background()

	if _, err := c.AddPipe(ctx, &Pipe{}); err != nil {
		t.Fatal(err)
	}
	want := []string{"bandwidth", "bandwidthMetric", "buckets", "codel_ecn_enable", "codel_enable", "codel_interval",
		"codel_target", "delay", "description", "enabled", "fqcodel_flows", "fqcodel_limit", "fqcodel_quantum",
		"mask", "number", "pie_enable", "queue", "scheduler"}
	if len(keys) != len(want) {
		t.Fatalf("posted keys %v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("posted keys %v, want %v", keys, want)
		}
	}
	if paths[len(paths)-1] != "/api/trafficshaper/service/reconfigure" {
		t.Fatalf("reconfigure not called last: %v", paths)
	}
	got, err := c.GetPipe(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if got.Number != "7" || got.Bandwidth != "100" || string(got.BandwidthMetric) != "Mbit" ||
		string(got.Scheduler) != "fq_codel" || got.Description != "wan" {
		t.Fatalf("got %+v", got)
	}
}

func TestQueueUsesQueueMonadAndReadsPipeRelation(t *testing.T) {
	var keys, paths []string
	c := newFake(t, "queue", "/api/trafficshaper/settings/addQueue", "/api/trafficshaper/settings/getQueue/abc",
		`{"queue":{"number":"3","enabled":"1","pipe":{"p-1":{"value":"wan","selected":1},"p-2":{"value":"lan","selected":0}},"weight":"100","mask":{"none":{"value":"(none)","selected":1}},"description":"q"}}`,
		&keys, &paths)
	ctx := context.Background()

	if _, err := c.AddQueue(ctx, &Queue{Pipe: "p-1"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"buckets", "codel_ecn_enable", "codel_enable", "codel_interval", "codel_target", "description",
		"enabled", "mask", "number", "pie_enable", "pipe", "weight"}
	if len(keys) != len(want) {
		t.Fatalf("posted keys %v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("posted keys %v, want %v", keys, want)
		}
	}
	if paths[len(paths)-1] != "/api/trafficshaper/service/reconfigure" {
		t.Fatalf("reconfigure not called last: %v", paths)
	}
	got, err := c.GetQueue(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Pipe) != "p-1" || got.Weight != "100" || got.Number != "3" {
		t.Fatalf("got %+v", got)
	}
}
