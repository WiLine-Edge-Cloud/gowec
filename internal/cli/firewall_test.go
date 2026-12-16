package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WiLine-Edge-Cloud/gowec/internal/config"
	"github.com/WiLine-Edge-Cloud/gowec/pkg/wec"
)

func TestMoveNeighbours(t *testing.T) {
	rules := []wec.ACLRule{
		{ID: "r20", Number: 20}, {ID: "r1", Number: 1}, {ID: "r33", Number: 33},
		{ID: "r10", Number: 10}, {ID: "r32", Number: 32},
	}
	cases := []struct {
		rule, anchor   string
		before         bool
		previous, next string
	}{
		{"r33", "r10", false, "r10", "r20"},
		{"r32", "r20", true, "r10", "r20"},
		{"r1", "r33", false, "r33", ""},
		{"r33", "r1", true, "", "r1"},
		{"r20", "r10", false, "r10", "r32"},
		{"r20", "r32", true, "r10", "r32"},
	}
	for _, c := range cases {
		previous, next := moveNeighbours(rules, c.rule, c.anchor, c.before)
		if previous != c.previous || next != c.next {
			t.Errorf("moveNeighbours(%s, %s, before=%v) = (%q, %q), want (%q, %q)",
				c.rule, c.anchor, c.before, previous, next, c.previous, c.next)
		}
	}
}

func TestACLRuleMoveSendsBothNeighbours(t *testing.T) {
	var moves []string
	var body map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			moves = append(moves, r.URL.Path)
			body = nil
			json.NewDecoder(r.Body).Decode(&body)
			w.Write([]byte(`{"status":"done"}`))
		case strings.HasSuffix(r.URL.Path, "/rules"):
			w.Write([]byte(`{"items":[{"id":"r10","number":10},{"id":"r20","number":20},{"id":"r30","number":30}],"total":3}`))
		default:
			w.Write([]byte(`{"items":[{"id":"a1","name":"web-acl"}],"total":1}`))
		}
	}))
	defer srv.Close()
	for _, name := range []string{"GOWEC_CONTEXT", "GOWEC_API_URL", "GOWEC_TOKEN"} {
		t.Setenv(name, "")
	}
	app := &App{
		Version: "test", Out: &bytes.Buffer{}, Err: &bytes.Buffer{},
		Cfg: &config.Config{CurrentContext: "t", Contexts: map[string]*config.Context{"t": {APIURL: srv.URL, Token: "wec_test_k_s"}}},
	}
	move := func(args ...string) error {
		return Execute(context.Background(), app, append([]string{"firewall", "acl", "rule", "move", "web-acl"}, args...))
	}

	if err := move("30", "--before", "20"); err != nil {
		t.Fatal(err)
	}
	if len(moves) != 1 || !strings.HasSuffix(moves[0], "/network-acls/a1/rules/r30/move") {
		t.Fatalf("moves = %v", moves)
	}
	if body["previous_rule_id"] != "r10" || body["next_rule_id"] != "r20" {
		t.Fatalf("move body = %v", body)
	}

	var usage *UsageError
	if err := move("30", "--before", "30"); !errors.As(err, &usage) {
		t.Fatalf("a rule moved before itself: err = %v", err)
	}
	for _, args := range [][]string{{"20", "--after", "10"}, {"20", "--before", "30"}} {
		if err := move(args...); err != nil {
			t.Fatalf("move %v, already there: %v", args, err)
		}
	}
	if len(moves) != 1 {
		t.Fatalf("a move that changes nothing was sent: %v", moves)
	}
}
