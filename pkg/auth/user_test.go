package auth

import (
	"context"
	"os"
	"testing"

	"github.com/browningluke/opnsense-go/pkg/api"
)

func TestUser(t *testing.T) {
	opnsense_url := os.Getenv("OPNSENSE_URI")
	opnsense_key := os.Getenv("OPNSENSE_API_KEY")
	opnsense_secret := os.Getenv("OPNSENSE_API_SECRET")

	api_client := api.NewClient(api.Options{
		Uri:           opnsense_url,
		APIKey:        opnsense_key,
		APISecret:     opnsense_secret,
		AllowInsecure: true,
		MaxBackoff:    30,
		MinBackoff:    1,
		MaxRetries:    4,
	})

	controller := Controller{
		Api: api_client,
	}
	ctx := context.Background()

	user := &User{
		Name:     "test",
		Disabled: "0",
		Password: "test123",
		Comment:  "Test comment",
		Email:    "test@test.nl",
		Fullname: "Test description full name",
	}

	key, err := controller.AddUser(ctx, user)
	if err != nil {
		t.Fatalf("Failed to add user: %v", err)
	}
	t.Logf("Added user with key: %s", key)

	respUser, err := controller.GetUser(ctx, key)
	if err != nil {
		t.Fatalf("Failed to get user: %v", err)
	}
	t.Logf("Retrieved user: %+v", respUser)
	if respUser.Name != user.Name {
		t.Fatalf("Retrieved user name does not match: got %s, want %s", respUser.Name, user.Name)
	}

	if respUser.Password != "" {
		t.Fatalf("password must read back empty")
	}

	rows, err := controller.UserSearch(ctx)
	if err != nil {
		t.Fatalf("Failed to search users: %v", err)
	}
	found := false
	for _, row := range rows.Rows {
		if row.Id == key {
			found = row.Name == user.Name && row.Scope == "user" && row.UserId != ""
		}
	}
	if !found {
		t.Fatalf("search did not return the user with its uid and scope")
	}

	// An empty password keeps the stored one; an empty list leaves every group.
	user.Disabled = "1"
	user.Password = ""
	user.Comment = "Updated comment"
	user.GroupMemberships = &api.SelectedMapList{}
	err = controller.UpdateUser(ctx, key, user)
	if err != nil {
		t.Fatalf("Failed to update user: %v", err)
	}
	t.Logf("Updated user with key: %s", key)

	respUser, err = controller.GetUser(ctx, key)
	if err != nil {
		t.Fatalf("Failed to get user: %v", err)
	}
	t.Logf("Retrieved user: %+v", respUser)

	err = controller.DeleteUser(ctx, key)
	if err != nil {
		t.Fatalf("Failed to delete user: %v", err)
	}
	t.Logf("Deleted user with key: %s", key)
}
