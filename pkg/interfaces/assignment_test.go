package interfaces

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
	"github.com/browningluke/opnsense-go/pkg/errs"
)

// applyOnly checks that the write queued no key but key, then applies it.
func applyOnly(t *testing.T, ctx context.Context, c Controller, key string) {
	t.Helper()
	search, err := c.AssignmentSearch(ctx)
	if err != nil {
		t.Fatalf("AssignmentSearch: %v", err)
	}
	for _, row := range search.Rows {
		if row.PendingAction != "" && row.Identifier != key {
			t.Fatalf("the write also queued %q (%s); not applying", row.Identifier, row.PendingAction)
		}
	}
	res, err := c.AssignmentReconfigure(ctx)
	if err != nil || res.Status != "ok" {
		t.Fatalf("AssignmentReconfigure: %v %+v", err, res)
	}
}

// TestAssignment assigns a VLAN on the LAN parent (vtnet1) to a new interface,
// changes it, and removes both. It never touches the WAN assignment.
func TestAssignment(t *testing.T) {
	controller := Controller{Api: api.NewClient(api.Options{
		Uri:           os.Getenv("OPNSENSE_URI"),
		APIKey:        os.Getenv("OPNSENSE_API_KEY"),
		APISecret:     os.Getenv("OPNSENSE_API_SECRET"),
		AllowInsecure: true,
		MaxBackoff:    30,
		MinBackoff:    1,
		MaxRetries:    4,
	})}
	ctx := context.Background()

	vlanID, err := controller.AddVlan(ctx, &Vlan{
		Description: "iac-acc",
		Parent:      "vtnet1",
		Tag:         "4093",
		Priority:    "0",
		Device:      "vlan0.4093",
	})
	if err != nil {
		t.Fatalf("AddVlan: %v", err)
	}
	t.Cleanup(func() {
		if err := controller.DeleteVlan(ctx, vlanID); err != nil {
			t.Errorf("DeleteVlan: %v", err)
		}
	})

	sent := &Assignment{
		Description: "iac_acc",
		Device:      "vlan0.4093",
		Enable:      "0",
		Lock:        "0",
	}
	key, err := controller.AddAssignment(ctx, sent)
	if err != nil {
		t.Fatalf("AddAssignment: %v", err)
	}
	t.Logf("assigned as %q", key)
	applyOnly(t, ctx, controller, key)
	deleted := false
	t.Cleanup(func() {
		if !deleted {
			if err := controller.DeleteAssignment(ctx, key); err != nil {
				t.Errorf("DeleteAssignment: %v", err)
			}
			applyOnly(t, ctx, controller, key)
		}
	})

	got, err := controller.GetAssignment(ctx, key)
	if err != nil {
		t.Fatalf("GetAssignment: %v", err)
	}
	if *got != *sent {
		t.Fatalf("round trip after add:\n got %+v\nsent %+v", *got, *sent)
	}

	sent.Description = "iac_acc_changed"
	sent.Enable = "1"
	sent.IPv4Type = "staticv4"
	sent.IPv4Address = "192.0.2.1/24"
	if err := controller.UpdateAssignment(ctx, key, sent); err != nil {
		t.Fatalf("UpdateAssignment: %v", err)
	}
	applyOnly(t, ctx, controller, key)
	got, err = controller.GetAssignment(ctx, key)
	if err != nil {
		t.Fatalf("GetAssignment: %v", err)
	}
	if *got != *sent {
		t.Fatalf("round trip after update:\n got %+v\nsent %+v", *got, *sent)
	}

	pending, err := controller.AssignmentPending(ctx)
	if err != nil {
		t.Fatalf("AssignmentPending: %v", err)
	}
	if pending.Status != "ok" {
		t.Errorf("pending status after reconfigure = %q, want ok", pending.Status)
	}

	if err := controller.DeleteAssignment(ctx, key); err != nil {
		t.Fatalf("DeleteAssignment: %v", err)
	}
	deleted = true
	applyOnly(t, ctx, controller, key)
	var notFound *errs.NotFoundError
	if _, err := controller.GetAssignment(ctx, key); !errors.As(err, &notFound) {
		t.Fatalf("GetAssignment after delete: want not found, got %v", err)
	}
}
