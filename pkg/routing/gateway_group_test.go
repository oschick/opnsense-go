package routing

import (
	"context"
	"os"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

func TestGatewayGroup(t *testing.T) {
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

	var gwIDs []string
	defer func() {
		for _, id := range gwIDs {
			if err := controller.DeleteGateway(ctx, id); err != nil {
				t.Errorf("DeleteGateway failed: %v", err)
			}
		}
	}()
	for i, name := range []string{"opnsense_go_grp_a", "opnsense_go_grp_b"} {
		id, err := controller.AddGateway(ctx, &Gateway{
			Name:           name,
			Interface:      api.SelectedMap("lan"),
			IPProtocol:     api.SelectedMap("inet"),
			Gateway:        []string{"192.0.2.1", "192.0.2.2"}[i],
			MonitorDisable: "1",
			Priority:       "255",
			Weight:         "1",
		})
		if err != nil {
			t.Fatalf("AddGateway %s failed: %v", name, err)
		}
		gwIDs = append(gwIDs, id)
	}

	grp := &GatewayGroup{
		Name:        "opnsense_go_grp",
		Tier1:       api.SelectedMapList{"opnsense_go_grp_a"},
		Tier2:       api.SelectedMapList{"opnsense_go_grp_b"},
		Trigger:     api.SelectedMap("down"),
		PoolOptions: api.SelectedMap(""),
		Description: "opnsense-go acceptance test",
	}
	id, err := controller.AddGatewayGroup(ctx, grp)
	if err != nil {
		t.Fatalf("AddGatewayGroup failed: %v", err)
	}
	defer func() {
		if err := controller.DeleteGatewayGroup(ctx, id); err != nil {
			t.Errorf("DeleteGatewayGroup failed: %v", err)
		}
	}()

	got, err := controller.GetGatewayGroup(ctx, id)
	if err != nil {
		t.Fatalf("GetGatewayGroup failed: %v", err)
	}
	if got.Name != grp.Name || got.Trigger.String() != "down" ||
		len(got.Tier1) != 1 || got.Tier1[0] != "opnsense_go_grp_a" ||
		len(got.Tier2) != 1 || got.Tier2[0] != "opnsense_go_grp_b" || len(got.Tier3) != 0 {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	grp.Tier1 = api.SelectedMapList{"opnsense_go_grp_a", "opnsense_go_grp_b"}
	grp.Tier2 = api.SelectedMapList{}
	grp.Trigger = api.SelectedMap("downloss")
	if err := controller.UpdateGatewayGroup(ctx, id, grp); err != nil {
		t.Fatalf("UpdateGatewayGroup failed: %v", err)
	}

	got, err = controller.GetGatewayGroup(ctx, id)
	if err != nil {
		t.Fatalf("GetGatewayGroup after update failed: %v", err)
	}
	if got.Trigger.String() != "downloss" || len(got.Tier1) != 2 || len(got.Tier2) != 0 {
		t.Fatalf("update read-back mismatch: %+v", got)
	}

	// The search rows carry the stored tier values.
	res, err := controller.GatewayGroupSearch(ctx)
	if err != nil {
		t.Fatalf("GatewayGroupSearch failed: %v", err)
	}
	for _, row := range res.Rows {
		if row.Id == id {
			if row.Tier1 != "opnsense_go_grp_a,opnsense_go_grp_b" || row.Tier2 != "" {
				t.Fatalf("search row mismatch: %+v", row)
			}
			return
		}
	}
	t.Fatalf("group %s not in search rows", id)
}
