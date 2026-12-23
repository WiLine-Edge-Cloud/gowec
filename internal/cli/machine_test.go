package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WiLine-Edge-Cloud/gowec/internal/config"
)

func testApp(t *testing.T, handler http.HandlerFunc) (*App, *bytes.Buffer) {
	t.Helper()
	for _, name := range []string{"GOWEC_CONTEXT", "GOWEC_API_URL", "GOWEC_TOKEN"} {
		t.Setenv(name, "")
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	out := &bytes.Buffer{}
	return &App{
		Version: "test",
		Cfg: &config.Config{
			CurrentContext: "test",
			Contexts:       map[string]*config.Context{"test": {APIURL: srv.URL, Token: "wec_test_k_s"}},
		},
		Out: out,
		Err: &bytes.Buffer{},
	}, out
}

// A rename is done when the API answers: there is no job, and asking for
// one would turn a rename that worked into Not Found.
func TestRenameWithoutAJobIsDone(t *testing.T) {
	app, out := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/public/v1") {
		case "GET /machines/my-vm":
			w.Write([]byte(`{"id":"vm-1","name":"my-vm"}`))
		case "PATCH /machines/vm-1":
			w.Write([]byte(`{"status":"pending","job_id":null,"resource_id":"vm-1"}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	for _, tc := range []struct {
		flag, want string
	}{
		{"", "my-vm is now my-vm-b\n"},
		{"-d", "my-vm is now my-vm-b\n"},
		{"-q", "vm-1\n"},
	} {
		out.Reset()
		args := []string{"vm", "rename", "my-vm", "--name", "my-vm-b"}
		if tc.flag != "" {
			args = append(args, tc.flag)
		}
		if err := Execute(context.Background(), app, args); err != nil {
			t.Fatalf("rename %s: %v", tc.flag, err)
		}
		if got := out.String(); !strings.HasSuffix(got, tc.want) || strings.Contains(got, "job ") {
			t.Errorf("rename %s printed %q, want %q", tc.flag, got, tc.want)
		}
	}
}

func TestJobWaitNeedsAnID(t *testing.T) {
	app, out := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	if err := Execute(context.Background(), app, []string{"job", "wait", ""}); err == nil {
		t.Fatalf("job wait with an empty id succeeded: %q", out.String())
	}
}
