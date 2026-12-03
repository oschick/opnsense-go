package routing

import (
	"context"
	"os"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

func TestGateway(t *testing.T) {
	if os.Getenv("OPNSENSE_URI") == "" {
		t.Skip("OPNSENSE_URI not set")
	}
	controller := Controller{
		Api: api.NewClient(api.Options{
			Uri:           os.Getenv("OPNSENSE_URI"),
			APIKey:        os.Getenv("OPNSENSE_API_KEY"),
			APISecret:     os.Getenv("OPNSENSE_API_SECRET"),
			AllowInsecure: true,
			MaxBackoff:    30,
			MinBackoff:    1,
			MaxRetries:    4,
		}),
	}
	ctx := context.Background()

	gw := &Gateway{
		Disabled:       "1",
		Name:           "opnsense_go_test",
		Description:    "opnsense-go acceptance test",
		Interface:      api.SelectedMap("lan"),
		IPProtocol:     api.SelectedMap("inet"),
		Gateway:        "192.0.2.1",
		MonitorDisable: "1",
		Priority:       "255",
		Weight:         "1",
	}

	id, err := controller.AddGateway(ctx, gw)
	if err != nil {
		t.Fatalf("AddGateway failed: %v", err)
	}
	defer func() {
		if err := controller.DeleteGateway(ctx, id); err != nil {
			t.Errorf("DeleteGateway failed: %v", err)
		}
	}()

	got, err := controller.GetGateway(ctx, id)
	if err != nil {
		t.Fatalf("GetGateway failed: %v", err)
	}
	if got.Name != gw.Name || got.Gateway != gw.Gateway || got.Interface.String() != "lan" {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	gw.Description = "opnsense-go acceptance test (updated)"
	if err := controller.UpdateGateway(ctx, id, gw); err != nil {
		t.Fatalf("UpdateGateway failed: %v", err)
	}
}
