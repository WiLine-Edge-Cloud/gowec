package cli

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WiLine-Edge-Cloud/gowec/internal/config"
)

// A mistyped action or output format is a usage error before any request:
// a write, or a purchase, must not go through and then report failure.
func TestBadCommandLineIsRejectedBeforeAnyRequest(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Write([]byte(`{"job_id":"j1","status":"pending"}`))
	}))
	defer srv.Close()
	t.Setenv("GOWEC_API_URL", srv.URL)
	t.Setenv("GOWEC_TOKEN", "wec_test_k_s")

	for _, line := range []string{
		"vm lst",
		"vm reboot web-1 -d -o xml",
	} {
		var out bytes.Buffer
		app := &App{Version: "test", Cfg: &config.Config{}, Out: &out, Err: &out}
		err := Execute(context.Background(), app, strings.Fields(line))
		var usage *UsageError
		if !errors.As(err, &usage) {
			t.Errorf("gowec %s: err = %v, want a usage error", line, err)
		}
		if requests != 0 {
			t.Errorf("gowec %s: %d requests reached the API", line, requests)
			requests = 0
		}
	}
}
