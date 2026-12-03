package firewall

import (
	"context"
	"os"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

func TestGroup(t *testing.T) {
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

	group := &Group{
		Name:        "opnsensegotest",
		Members:     api.SelectedMapList{"lan"},
		NoGroup:     "0",
		Sequence:    "0",
		Description: "opnsense-go acceptance test",
	}

	id, err := controller.AddGroup(ctx, group)
	if err != nil {
		t.Fatalf("AddGroup failed: %v", err)
	}
	defer func() {
		if err := controller.DeleteGroup(ctx, id); err != nil {
			t.Errorf("DeleteGroup failed: %v", err)
		}
	}()

	got, err := controller.GetGroup(ctx, id)
	if err != nil {
		t.Fatalf("GetGroup failed: %v", err)
	}
	if got.Name != group.Name || got.Members.String() != "lan" {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	group.Description = "opnsense-go acceptance test (updated)"
	if err := controller.UpdateGroup(ctx, id, group); err != nil {
		t.Fatalf("UpdateGroup failed: %v", err)
	}
}
