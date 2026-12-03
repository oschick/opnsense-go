package tunables

import (
	"context"
	"os"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

func TestTunable(t *testing.T) {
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

	// Not an OID, so the reconfigure leaves the live system untouched.
	tun := &Tunable{
		Tunable:     "opnsense_go.test",
		Value:       "1",
		Description: "opnsense-go acceptance test",
	}

	id, err := controller.AddTunable(ctx, tun)
	if err != nil {
		t.Fatalf("AddTunable failed: %v", err)
	}
	defer func() {
		if err := controller.DeleteTunable(ctx, id); err != nil {
			t.Errorf("DeleteTunable failed: %v", err)
		}
	}()

	got, err := controller.GetTunable(ctx, id)
	if err != nil {
		t.Fatalf("GetTunable failed: %v", err)
	}
	if got.Tunable != tun.Tunable || got.Value != tun.Value || got.Description != tun.Description {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	tun.Value = "2"
	if err := controller.UpdateTunable(ctx, id, tun); err != nil {
		t.Fatalf("UpdateTunable failed: %v", err)
	}
}
