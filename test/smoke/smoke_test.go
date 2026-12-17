//go:build smoke

// Package smoke runs the gowec binary against a real WEC API with read-only
// commands: lists, gets, help, and refusals that never reach the API. Nothing
// in it creates, changes, deletes or buys anything.
//
// It uses one of your saved contexts (gowec context list):
//
//	GOWEC_SMOKE_CONTEXT=staging make smoke
//
// or a key in the environment: GOWEC_TOKEN=… GOWEC_API_URL=https://… make smoke.
// GOWEC_BIN tests another binary; GOWEC_SMOKE_PREPAID=1 adds the prepaid-only
// reads (wallet, plans, bundles, prices), for an API that has them.
package smoke

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var bin string

func TestMain(m *testing.M) {
	if os.Getenv("GOWEC_SMOKE_CONTEXT") == "" && os.Getenv("GOWEC_TOKEN") == "" {
		fmt.Fprintln(os.Stderr, "smoke: set GOWEC_SMOKE_CONTEXT to a saved context, or GOWEC_TOKEN and GOWEC_API_URL")
		os.Exit(2)
	}
	bin = os.Getenv("GOWEC_BIN")
	if bin == "" {
		dir, err := os.MkdirTemp("", "gowec-smoke-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer os.RemoveAll(dir)
		bin = filepath.Join(dir, "gowec")
		build := exec.Command("go", "build", "-o", bin, "../../cmd/gowec")
		build.Stdout, build.Stderr = os.Stderr, os.Stderr
		if err := build.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "building gowec:", err)
			os.Exit(1)
		}
	}
	code := m.Run()
	os.Exit(code)
}

type result struct {
	Out, Err string
	Code     int
}

// gowec runs a read-only command against the smoke context, with no terminal.
func gowec(t *testing.T, args ...string) result {
	t.Helper()
	if ctx := os.Getenv("GOWEC_SMOKE_CONTEXT"); ctx != "" {
		args = append([]string{"--context", ctx}, args...)
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	cmd.Stdin = strings.NewReader("")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	r := result{Out: out.String(), Err: errb.String()}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.Code = exit.ExitCode()
	case err != nil:
		t.Fatalf("running gowec: %v", err)
	}
	t.Logf("$ gowec %s → exit %d", strings.Join(args, " "), r.Code)
	return r
}

func ok(t *testing.T, r result) {
	t.Helper()
	if r.Code != 0 {
		t.Fatalf("exit %d\n%s%s", r.Code, r.Out, r.Err)
	}
}

// items reads -o json output that must be an array of objects with ids.
func items(t *testing.T, r result) []map[string]any {
	t.Helper()
	ok(t, r)
	var v []map[string]any
	if err := json.Unmarshal([]byte(r.Out), &v); err != nil {
		t.Fatalf("-o json is not an array of objects: %v\n%.300s", err, r.Out)
	}
	return v
}

func TestSmoke_Basics(t *testing.T) {
	ok(t, gowec(t, "version"))
	r := gowec(t, "--help")
	ok(t, r)
	if !strings.Contains(r.Out, "RESOURCES") {
		t.Errorf("--help has no RESOURCES section")
	}
	ok(t, gowec(t, "auth", "status"))
}

// Every list answers in table, JSON and with -q.
func TestSmoke_Lists(t *testing.T) {
	lists := [][]string{
		{"zone", "list"}, {"size", "list"}, {"template", "list"}, {"disk", "list"},
		{"vm", "list"}, {"volume", "list"}, {"snapshot", "list"}, {"snapshot", "policy", "list"},
		{"network", "list"}, {"vpc", "list"}, {"address", "list"},
		{"firewall", "acl", "list"}, {"firewall", "sg", "list"},
		{"ssh-key", "list"}, {"ticket", "list"}, {"vpn", "office", "list"},
	}
	if os.Getenv("GOWEC_SMOKE_PREPAID") != "" {
		lists = append(lists, []string{"plan", "list"}, []string{"bundle", "list"}, []string{"price", "list"},
			[]string{"wallet", "transactions"})
	}
	for _, l := range lists {
		t.Run(strings.Join(l, " "), func(t *testing.T) {
			ok(t, gowec(t, l...))
			items(t, gowec(t, append(l, "-o", "json")...))
			ok(t, gowec(t, append(l, "-o", "yaml")...))
		})
	}
}

// The first of each kind can be read on its own, by id and by name.
func TestSmoke_Gets(t *testing.T) {
	for _, kind := range []string{"vm", "volume", "network", "vpc"} {
		t.Run(kind, func(t *testing.T) {
			all := items(t, gowec(t, kind, "list", "-o", "json"))
			if len(all) == 0 {
				t.Skipf("the account has no %s to read", kind)
			}
			id, _ := all[0]["id"].(string)
			name, _ := all[0]["name"].(string)
			r := gowec(t, kind, "get", id, "-o", "json")
			ok(t, r)
			var got map[string]any
			if err := json.Unmarshal([]byte(r.Out), &got); err != nil || got["id"] != id {
				t.Errorf("%s get %s -o json: id %v, err %v", kind, id, got["id"], err)
			}
			if name != "" {
				ok(t, gowec(t, kind, "get", name))
			}
		})
	}
	if os.Getenv("GOWEC_SMOKE_PREPAID") != "" {
		ok(t, gowec(t, "wallet", "show"))
	}
}

// Mistakes are refused with the right exit code.
func TestSmoke_Refusals(t *testing.T) {
	if r := gowec(t, "vm", "get", "gowec-smoke-no-such-vm"); r.Code != 1 {
		t.Errorf("unknown VM: exit %d, want 1\n%s", r.Code, r.Err)
	}
	if r := gowec(t, "vm", "lst"); r.Code != 2 {
		t.Errorf("mistyped action: exit %d, want 2", r.Code)
	}
	if r := gowec(t, "vm", "list", "-o", "xml"); r.Code != 2 {
		t.Errorf("bad -o: exit %d, want 2", r.Code)
	}
	// An unknown context is refused (#14); it replaces the smoke context.
	cmd := exec.Command(bin, "--context", "gowec-smoke-no-such-context", "vm", "list")
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Errorf("unknown context: %v, want exit 2", err)
	}
	// Deleting without --yes and without a terminal is refused before anything
	// is sent; the name doesn't exist, so it can't delete anything either way.
	if r := gowec(t, "volume", "delete", "gowec-smoke-no-such-volume"); r.Code == 0 {
		t.Errorf("volume delete of an unknown name exited 0")
	}
}
