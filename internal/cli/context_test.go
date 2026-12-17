package cli

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// With a token in the environment, a mistyped context used to fall back to
// the default host: a write would go to another deployment.
func TestUnknownContextSendsNothing(t *testing.T) {
	app, _ := testApp(t, func(http.ResponseWriter, *http.Request) {
		t.Error("a request reached the API")
	})
	t.Setenv("GOWEC_API_URL", app.Cfg.Contexts["test"].APIURL)
	t.Setenv("GOWEC_TOKEN", "wec_test_k_s")

	check := func(args ...string) {
		t.Helper()
		err := Execute(context.Background(), app, args)
		var usage *UsageError
		if !errors.As(err, &usage) || !strings.Contains(err.Error(), "the saved ones are test") {
			t.Errorf("gowec %v: err = %v", args, err)
		}
	}
	check("vm", "stop", "web-1", "--context", "Test")
	t.Setenv("GOWEC_CONTEXT", "nope")
	check("vm", "stop", "web-1")
}
