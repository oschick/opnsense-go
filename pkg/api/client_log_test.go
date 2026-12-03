package api

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDoRequestLogsNoBodiesOrCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"result":"saved","token":"response-secret"}`)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	c := NewClient(Options{
		Uri: srv.URL, APIKey: "key-secret", APISecret: "api-secret", MaxRetries: 1,
		Logger: log.New(&buf, "", 0),
	})

	resp := &struct{}{}
	err := c.doRequest(context.Background(), "POST", "/x/set", map[string]string{"password": "hunter2"}, resp)
	if err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	for _, secret := range []string{"hunter2", "response-secret", "Authorization", "key-secret", "api-secret", c.getAuth()} {
		if strings.Contains(out, secret) {
			t.Errorf("log output contains %q: %s", secret, out)
		}
	}
	for _, want := range []string{"POST /api/x/set", "200"} {
		if !strings.Contains(out, want) {
			t.Errorf("log output lacks %q: %s", want, out)
		}
	}
}
