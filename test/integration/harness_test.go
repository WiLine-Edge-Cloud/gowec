//go:build integration

// Package integration runs the gowec binary, as a separate process, against a
// fake WEC public API. Each test replays one GitHub issue's report and checks
// that the fixed behaviour is what the issue asked for.
//
// The binary is built from this checkout unless GOWEC_BIN names another one,
// so the same tests can be run against a released version to show which
// issues it still has:
//
//	make test-integration                                # this checkout
//	GOWEC_BIN=/path/to/gowec-v0.4.2 make test-integration  # an older release
package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// bin is the gowec binary under test.
var bin string

func TestMain(m *testing.M) {
	bin = os.Getenv("GOWEC_BIN")
	if bin == "" {
		dir, err := os.MkdirTemp("", "gowec-it-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		bin = filepath.Join(dir, "gowec")
		build := exec.Command("go", "build", "-o", bin, "../../cmd/gowec")
		build.Stdout, build.Stderr = os.Stderr, os.Stderr
		if err := build.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "building gowec:", err)
			os.Exit(1)
		}
		code := m.Run()
		os.RemoveAll(dir)
		os.Exit(code)
	}
	os.Exit(m.Run())
}

// ---------------------------------------------------------------------------
// The fake API

const prefix = "/api/public/v1"

// call is one request the fake API received.
type call struct {
	Method  string
	Path    string // without the /api/public/v1 prefix
	Query   string
	Body    map[string]any
	IdemKey string
}

func (c call) String() string {
	s := c.Method + " " + c.Path
	if c.Query != "" {
		s += "?" + c.Query
	}
	return s
}

// handler answers one route. vars holds the {name} parts of its pattern.
type handler func(w http.ResponseWriter, r *http.Request, vars map[string]string, body map[string]any)

type route struct {
	method  string
	pattern *regexp.Regexp
	names   []string
	h       handler
}

// api is a fake public API: routes registered by the test, and a log of every
// call. A route nobody registered answers 404 in the API's error shape and is
// remembered, so a test can say exactly which call it didn't expect.
type api struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	routes []route
	calls  []call
}

func newAPI(t *testing.T) *api {
	t.Helper()
	a := &api{t: t}
	a.srv = httptest.NewServer(http.HandlerFunc(a.serve))
	t.Cleanup(a.srv.Close)
	// Every command may ask who it is talking to.
	a.on("GET", "/whoami", json200(map[string]any{
		"account": map[string]any{"id": "acc-1", "name": "Test account"},
		"key":     map[string]any{"name": "it", "permissions": []string{"*"}},
	}))
	return a
}

var varPattern = regexp.MustCompile(`\{(\w+)\}`)

// on registers a route. Patterns use {name} for one path segment; a route
// registered later wins over an earlier one for the same request.
func (a *api) on(method, pattern string, h handler) {
	var names []string
	segs := strings.Split(pattern, "/")
	for i, s := range segs {
		if m := varPattern.FindStringSubmatch(s); m != nil && m[0] == s {
			names = append(names, m[1])
			segs[i] = `([^/]+)`
		} else {
			segs[i] = regexp.QuoteMeta(s)
		}
	}
	re := "^" + strings.Join(segs, "/") + "$"
	a.mu.Lock()
	a.routes = append([]route{{method, regexp.MustCompile(re), names, h}}, a.routes...)
	a.mu.Unlock()
}

func (a *api) serve(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, prefix)
	var body map[string]any
	if data, _ := io.ReadAll(r.Body); len(data) > 0 {
		_ = json.Unmarshal(data, &body)
	}
	a.mu.Lock()
	a.calls = append(a.calls, call{r.Method, path, r.URL.RawQuery, body, r.Header.Get("Idempotency-Key")})
	routes := a.routes
	a.mu.Unlock()

	if !strings.HasPrefix(r.URL.Path, prefix) || r.Header.Get("Authorization") != "Bearer "+token {
		apiError(w, 401, "unauthorized", "bad key or path")
		return
	}
	for _, rt := range routes {
		if rt.method != r.Method {
			continue
		}
		if m := rt.pattern.FindStringSubmatch(path); m != nil {
			vars := map[string]string{}
			for i, n := range rt.names {
				vars[n] = m[i+1]
			}
			rt.h(w, r, vars, body)
			return
		}
	}
	apiError(w, 404, "not_found", "the fake API has no route for "+r.Method+" "+path)
}

// log returns the calls so far.
func (a *api) log() []call {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]call(nil), a.calls...)
}

// writes returns the calls that could change something.
func (a *api) writes() []call {
	var out []call
	for _, c := range a.log() {
		if c.Method != "GET" {
			out = append(out, c)
		}
	}
	return out
}

// called reports whether a call matching method and a path regexp was made.
func (a *api) called(method, pathRE string) bool {
	re := regexp.MustCompile("^" + pathRE + "$")
	for _, c := range a.log() {
		if c.Method == method && re.MatchString(c.Path) {
			return true
		}
	}
	return false
}

// unrouted lists the calls nobody registered a route for.
func (a *api) unrouted() []string {
	var out []string
	for _, c := range a.log() {
		matched := false
		a.mu.Lock()
		for _, rt := range a.routes {
			if rt.method == c.Method && rt.pattern.MatchString(c.Path) {
				matched = true
				break
			}
		}
		a.mu.Unlock()
		if !matched {
			out = append(out, c.String())
		}
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", "req-test")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int, code, msg string, extra ...map[string]any) {
	e := map[string]any{"code": code, "message": msg, "request_id": "req-test"}
	for _, x := range extra {
		for k, v := range x {
			e[k] = v
		}
	}
	writeJSON(w, status, map[string]any{"error": e})
}

// json200 answers with v.
func json200(v any) handler {
	return func(w http.ResponseWriter, _ *http.Request, _ map[string]string, _ map[string]any) {
		writeJSON(w, 200, v)
	}
}

// status answers with v and the given status.
func status(code int, v any) handler {
	return func(w http.ResponseWriter, _ *http.Request, _ map[string]string, _ map[string]any) {
		writeJSON(w, code, v)
	}
}

// fail answers with the API's error shape.
func fail(code int, errCode, msg string, extra ...map[string]any) handler {
	return func(w http.ResponseWriter, _ *http.Request, _ map[string]string, _ map[string]any) {
		apiError(w, code, errCode, msg, extra...)
	}
}

// page is one page holding every item, the way the API pages a list.
func page(items ...map[string]any) map[string]any {
	if items == nil {
		items = []map[string]any{}
	}
	return map[string]any{"items": items, "page": 1, "per_page": 200, "total": len(items)}
}

// list answers a list route, honouring the ?name= filter the way the API does
// (an exact, any-case match).
func list(items ...map[string]any) handler {
	return func(w http.ResponseWriter, r *http.Request, _ map[string]string, _ map[string]any) {
		if want := r.URL.Query().Get("name"); want != "" {
			var hit []map[string]any
			for _, it := range items {
				if n, _ := it["name"].(string); strings.EqualFold(n, want) {
					hit = append(hit, it)
				}
			}
			writeJSON(w, 200, page(hit...))
			return
		}
		writeJSON(w, 200, page(items...))
	}
}

// byID answers GET /things/{id} from items, by id or (any case) name.
func byID(kind string, items ...map[string]any) handler {
	return func(w http.ResponseWriter, _ *http.Request, vars map[string]string, _ map[string]any) {
		for _, it := range items {
			if fmt.Sprint(it["id"]) == vars["id"] || strings.EqualFold(fmt.Sprint(it["name"]), vars["id"]) {
				writeJSON(w, 200, it)
				return
			}
		}
		apiError(w, 404, "not_found", "Nothing with that id exists on this account.")
	}
}

// accepted answers 202 with a job the fake has already finished.
func accepted(jobID, resourceID string) handler {
	return status(202, map[string]any{"job_id": jobID, "status": "pending", "resource_id": resourceID})
}

// job registers GET /jobs/{jobID} as finished with the given result.
func (a *api) job(jobID, status, resourceID string, extra ...map[string]any) {
	j := map[string]any{"job_id": jobID, "status": status, "created": "2026-12-16T14:46:52+0000"}
	if resourceID != "" {
		j["resource_id"] = resourceID
	}
	for _, x := range extra {
		for k, v := range x {
			j[k] = v
		}
	}
	a.on("GET", "/jobs/"+jobID, json200(j))
}

// ---------------------------------------------------------------------------
// Running gowec

const token = "wec_test_it_secret"

// deadProxy is a port nothing listens on.
const deadProxy = "http://127.0.0.1:9"

type result struct {
	Out, Err string
	Code     int
}

func (r result) String() string {
	return fmt.Sprintf("exit %d\n--- stdout\n%s--- stderr\n%s", r.Code, r.Out, r.Err)
}

// gowec runs the binary with no terminal, a key in GOWEC_TOKEN and the fake
// API as its host. Its config lives in the test's own folder.
func gowec(t *testing.T, a *api, args ...string) result {
	t.Helper()
	return gowecEnv(t, a, nil, args...)
}

func gowecEnv(t *testing.T, a *api, env map[string]string, args ...string) result {
	t.Helper()
	return runGowec(t, a, env, "", args...)
}

// gowecStdin runs gowec with stdin (not a terminal) holding input.
func gowecStdin(t *testing.T, env map[string]string, input string, args ...string) result {
	t.Helper()
	return runGowec(t, nil, env, input, args...)
}

func runGowec(t *testing.T, a *api, env map[string]string, input string, args ...string) result {
	t.Helper()
	home := t.TempDir()
	base := map[string]string{
		"HOME":          home,
		"GOWEC_CONFIG":  filepath.Join(home, "config.yaml"),
		"GOWEC_TOKEN":   token,
		"NO_COLOR":      "1",
		"PATH":          os.Getenv("PATH"),
		"GOWEC_CONTEXT": "",
		// A dead proxy for every host but the fake API on 127.0.0.1, which Go
		// never proxies: a gowec that falls back to a real API host (as v0.4.2
		// does for #14) fails at once instead of reaching it.
		"HTTPS_PROXY": deadProxy,
		"HTTP_PROXY":  deadProxy,
		"NO_PROXY":    "",
	}
	if a != nil {
		base["GOWEC_API_URL"] = a.srv.URL
	}
	for k, v := range env {
		base[k] = v
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = nil
	for k, v := range base {
		if v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Stdin = strings.NewReader(input) // no terminal: confirmations need --yes
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	res := result{Out: out.String(), Err: errb.String()}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		res.Code = exit.ExitCode()
	case err != nil:
		t.Fatalf("running gowec: %v", err)
	}
	t.Logf("$ gowec %s\n%s", strings.Join(args, " "), res)
	return res
}

// ---------------------------------------------------------------------------
// Assertions

func wantCode(t *testing.T, r result, code int) {
	t.Helper()
	if r.Code != code {
		t.Errorf("exit code = %d, want %d\n%s", r.Code, code, r)
	}
}

func wantIn(t *testing.T, text, what string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(text, s) {
			t.Errorf("%s does not contain %q:\n%s", what, s, text)
		}
	}
}

func wantNotIn(t *testing.T, text, what string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if strings.Contains(text, s) {
			t.Errorf("%s contains %q, and shouldn't:\n%s", what, s, text)
		}
	}
}

func wantNoWrites(t *testing.T, a *api) {
	t.Helper()
	if w := a.writes(); len(w) > 0 {
		t.Errorf("the API received writes, and shouldn't have: %v", w)
	}
}

func decodeJSON(t *testing.T, r result) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(r.Out), &v); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, r)
	}
	return v
}

// openIssue skips a check for something an issue asks that gowec doesn't do
// yet, so the suite stays green while the issue is tracked. GOWEC_OPEN_ISSUES=1
// (make test-open-issues) runs these checks, and they fail until it is fixed.
func openIssue(t *testing.T, why string) {
	t.Helper()
	if os.Getenv("GOWEC_OPEN_ISSUES") == "" {
		t.Skip("open: " + why + " (GOWEC_OPEN_ISSUES=1 runs this check)")
	}
}

// Fixed ids, so tests read like the issues.
const (
	vmID      = "11111111-1111-4111-8111-111111111111"
	vm2ID     = "11111111-1111-4111-8111-222222222222"
	rootVolID = "22222222-2222-4222-8222-111111111111"
	dataVolID = "22222222-2222-4222-8222-222222222222"
	newVolID  = "22222222-2222-4222-8222-333333333333"
	netID     = "33333333-3333-4333-8333-111111111111"
	vpcID     = "44444444-4444-4444-8444-111111111111"
	aclID     = "55555555-5555-4555-8555-111111111111"
	acl2ID    = "55555555-5555-4555-8555-222222222222"
	zoneID    = "66666666-6666-4666-8666-111111111111"
	officeID  = "77777777-7777-4777-8777-111111111111"
	jobID     = "88888888-8888-4888-8888-111111111111"
	keyID     = "99999999-9999-4999-8999-111111111111"
)
