package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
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

// The backups go first, and only a VM whose backups are all gone is deleted.
func TestDeleteWithBackupsStopsBeforeTheVM(t *testing.T) {
	const b1, b2, vm = "DELETE /backups/b-1", "DELETE /backups/b-2", "DELETE /machines/vm-1"
	for name, tc := range map[string]struct {
		line, machine, secondJob string
		sent                     []string
		fails                    bool
	}{
		"all deleted":       {"vm delete web-1 --delete-backups --yes", `{"id":"vm-1","name":"web-1"}`, "succeeded", []string{b1, b2, vm}, false},
		"a backup fails":    {"vm delete web-1 --delete-backups --yes", `{"id":"vm-1","name":"web-1"}`, "failed", []string{b1, b2}, true},
		"delete protection": {"vm delete web-1 --delete-backups --yes", `{"id":"vm-1","name":"web-1","delete_protection":true}`, "", nil, true},
		"without the flag":  {"vm delete web-1 --yes", `{"id":"vm-1","name":"web-1"}`, "", []string{vm}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var sent []string
			app, _ := testApp(t, func(w http.ResponseWriter, r *http.Request) {
				call := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/public/v1")
				if r.Method == http.MethodDelete {
					sent = append(sent, call)
				}
				switch call {
				case "GET /machines/web-1":
					w.Write([]byte(tc.machine))
				case "GET /backups":
					if r.URL.Query().Get("machine_id") != "vm-1" {
						t.Errorf("asked for the backups of %q", r.URL.RawQuery)
					}
					w.Write([]byte(`{"items":[{"id":"b-1"},{"id":"b-2"}],"total":2}`))
				case b1, vm:
					w.Write([]byte(`{"job_id":"job-ok"}`))
				case b2:
					w.Write([]byte(`{"job_id":"job-2"}`))
				case "GET /jobs/job-ok":
					w.Write([]byte(`{"job_id":"job-ok","status":"succeeded"}`))
				case "GET /jobs/job-2":
					w.Write([]byte(`{"job_id":"job-2","status":"` + tc.secondJob + `"}`))
				default:
					t.Errorf("unexpected call: %s", call)
				}
			})
			err := Execute(context.Background(), app, strings.Fields(tc.line))
			if (err != nil) != tc.fails || !slices.Equal(sent, tc.sent) {
				t.Errorf("err = %v, sent %v, want %v", err, sent, tc.sent)
			}
		})
	}
}
