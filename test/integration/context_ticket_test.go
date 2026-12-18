//go:build integration

package integration

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// savedContext writes a config with one context, "prod", pointing at host.
func savedContext(t *testing.T, host string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	cfg := "current: prod\ncontexts:\n  prod:\n    api_url: " + host + "\n    token: " + token + "\n"
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// #14: an unknown --context is an error naming the saved contexts, and
// nothing is sent, even with a key in GOWEC_TOKEN. Before, the host fell back
// to the built-in default, so a typo could send a write to another deployment.
func TestIssue14_UnknownContextFails(t *testing.T) {
	a := newAPI(t)
	cfg := savedContext(t, a.srv.URL)
	for _, args := range [][]string{
		{"--context", "nosuch", "vm", "list"},
		{"--context", "PROD", "vm", "list"}, // differs only in case
		{"--context", "nosuch", "vm", "reboot", "web-1"},
	} {
		// GOWEC_API_URL unset: the context decides the host.
		r := gowecEnv(t, nil, map[string]string{"GOWEC_CONFIG": cfg}, args...)
		wantCode(t, r, 2)
		wantIn(t, r.Err, "stderr", "no context", "prod")
		wantNotIn(t, r.Err, "stderr", "not logged in")
	}
	if n := len(a.log()); n != 0 {
		t.Errorf("%d requests were sent for an unknown context: %v", n, a.log())
	}
}

// #14: the same through $GOWEC_CONTEXT with a key in $GOWEC_TOKEN.
func TestIssue14_UnknownContextFromEnvFails(t *testing.T) {
	a := newAPI(t)
	cfg := savedContext(t, a.srv.URL)
	r := gowecEnv(t, nil, map[string]string{"GOWEC_CONFIG": cfg, "GOWEC_CONTEXT": "nosuch"}, "vm", "list")
	wantCode(t, r, 2)
	wantIn(t, r.Err, "stderr", "no context")
	if len(a.log()) != 0 {
		t.Errorf("requests were sent: %v", a.log())
	}
}

// #14: a saved context still works, and auth login --context still creates
// a new one.
func TestIssue14_SavedContextAndLoginStillWork(t *testing.T) {
	a := newAPI(t)
	a.on("GET", "/machines", list())
	cfg := savedContext(t, a.srv.URL)
	r := gowecEnv(t, nil, map[string]string{"GOWEC_CONFIG": cfg, "GOWEC_TOKEN": ""}, "--context", "prod", "vm", "list", "-o", "json")
	wantCode(t, r, 0)

	cmdEnv := map[string]string{"GOWEC_CONFIG": cfg, "GOWEC_TOKEN": ""}
	r = gowecStdin(t, cmdEnv, token+"\n", "auth", "login", "--context", "staging", "--api-url", a.srv.URL, "--token-stdin")
	wantCode(t, r, 0)
	data, _ := os.ReadFile(cfg)
	wantIn(t, string(data), "config", "staging:")
}

// tickets has one ticket from this month and one from long ago. Like the API,
// the list holds only the last 30 days unless start_date reaches further.
func tickets(t *testing.T) *api {
	a := newAPI(t)
	recent := map[string]any{"id": 2001, "number": "781450", "title": "recent", "state": "open", "created_at": "2026-12-10T10:00:00Z"}
	old := map[string]any{"id": 1234, "number": "123456", "title": "my old ticket", "state": "closed", "created_at": "2026-01-15T10:00:00Z"}
	a.on("GET", "/tickets", func(w http.ResponseWriter, r *http.Request, _ map[string]string, _ map[string]any) {
		since := r.URL.Query().Get("start_date")
		if since != "" && since <= "2026-01-15" {
			writeJSON(w, 200, page(recent, old))
			return
		}
		writeJSON(w, 200, page(recent))
	})
	a.on("GET", "/tickets/{id}", byID("ticket",
		map[string]any{"id": 2001, "number": "781450", "title": "recent", "state": "open", "articles": []any{}},
		map[string]any{"id": 1234, "number": "123456", "title": "my old ticket", "state": "closed", "articles": []any{}}))
	return a
}

// #15: a ticket older than 30 days is found by its number.
func TestIssue15_OldTicketByNumber(t *testing.T) {
	a := tickets(t)
	r := gowec(t, a, "ticket", "get", "123456")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "my old ticket")
	if !a.called("GET", "/tickets/1234") {
		t.Errorf("the old ticket's id 1234 was not read; calls: %v", a.log())
	}
	wantNotIn(t, r.Err, "stderr", "<!DOCTYPE html>")
}

// #15: an unknown number is not sent as an id, and a comment never goes to
// the ticket whose id happens to equal it.
func TestIssue15_UnknownNumberIsNotTakenForAnID(t *testing.T) {
	a := tickets(t)
	a.on("POST", "/tickets/{id}/comments", status(201, map[string]any{"id": 9}))
	a.on("POST", "/tickets/{id}/articles", status(201, map[string]any{"id": 9}))
	r := gowec(t, a, "ticket", "comment", "999999", "--message", "hello")
	if r.Code == 0 {
		t.Errorf("commenting on a ticket that doesn't exist succeeded")
	}
	wantNoWrites(t, a)
	for _, c := range a.log() {
		if strings.HasPrefix(c.Path, "/tickets/999999") {
			t.Errorf("the number was sent as an id: %s", c)
		}
	}
}

// #15, from its review (#43): an id typed with leading zeros still finds the
// ticket.
func TestIssue15_IDWithLeadingZeros(t *testing.T) {
	a := tickets(t)
	r := gowec(t, a, "ticket", "get", "001234")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "my old ticket")
	if !a.called("GET", "/tickets/1234") {
		t.Errorf("ticket 1234 was not read; calls: %v", a.log())
	}
}

// #15, from its review (#43): a reference that is no number is a usage error,
// not a search.
func TestIssue15_NotANumberIsAUsageError(t *testing.T) {
	a := tickets(t)
	r := gowec(t, a, "ticket", "get", "abc")
	wantCode(t, r, 2)
	wantNoWrites(t, a)
}
