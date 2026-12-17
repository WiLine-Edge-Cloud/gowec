//go:build integration

package integration

import (
	"strconv"
	"strings"
	"testing"
)

// #8: the API renames a VM at once and answers with no job: gowec says it is
// renamed and exits 0, and -d prints no empty job id.
func TestIssue8_RenameWithNoJobIsDone(t *testing.T) {
	a := newAPI(t)
	vm := map[string]any{"id": vmID, "name": "my-vm", "state": "Running"}
	a.on("GET", "/machines/{id}", byID("machine", vm))
	a.on("PATCH", "/machines/{id}", status(200, map[string]any{"status": "succeeded", "resource_id": vmID}))

	r := gowec(t, a, "vm", "rename", "my-vm", "--name", "my-vm-b")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "my-vm-b")

	r = gowec(t, a, "vm", "rename", "my-vm", "--name", "my-vm-b", "-d")
	wantCode(t, r, 0)
	wantNotIn(t, r.Out, "stdout", "job \n", "job wait \n")
	if a.called("GET", "/jobs/") {
		t.Errorf("gowec polled a job with an empty id")
	}
}

// aclRules is an ACL with rules 1, 10, 20, 32 and 33, as in issue #9.
func aclRules(t *testing.T) *api {
	a := newAPI(t)
	acl := map[string]any{"id": aclID, "name": "my-acl", "vpc_id": vpcID}
	a.on("GET", "/network-acls", list(acl))
	a.on("GET", "/network-acls/{id}", byID("acl", acl))
	var rules []map[string]any
	for _, n := range []int{1, 10, 20, 32, 33} {
		rules = append(rules, map[string]any{"id": "rule-" + strconv.Itoa(n), "number": n, "action": "allow", "protocol": "tcp",
			"traffic_type": "ingress", "start_port": nil, "end_port": nil, "icmp_type": nil, "icmp_code": nil})
	}
	a.on("GET", "/network-acls/{id}/rules", list(rules...))
	a.on("POST", "/network-acls/{id}/rules/{rule}/move", accepted(jobID, ""))
	a.job(jobID, "succeeded", "")
	return a
}

// #9: a moved rule goes between its two new neighbours: both ids are sent.
func TestIssue9_MoveSendsBothNeighbours(t *testing.T) {
	for _, tc := range []struct {
		args       []string
		prev, next string
	}{
		{[]string{"33", "--after", "10"}, "rule-10", "rule-20"},
		{[]string{"32", "--before", "20"}, "rule-10", "rule-20"},
	} {
		a := aclRules(t)
		r := gowec(t, a, append([]string{"firewall", "acl", "rule", "move", "my-acl"}, tc.args...)...)
		wantCode(t, r, 0)
		var body map[string]any
		for _, c := range a.writes() {
			if strings.HasSuffix(c.Path, "/move") {
				body = c.Body
			}
		}
		if body["previous_rule_id"] != tc.prev || body["next_rule_id"] != tc.next {
			t.Errorf("move %v sent %v, want previous_rule_id %s and next_rule_id %s (unrouted: %v)",
				tc.args, body, tc.prev, tc.next, a.unrouted())
		}
	}
}

// #9: a rule can't be its own anchor.
func TestIssue9_RuleCantBeItsOwnAnchor(t *testing.T) {
	a := aclRules(t)
	r := gowec(t, a, "firewall", "acl", "rule", "move", "my-acl", "20", "--before", "20")
	wantCode(t, r, 2)
	wantNoWrites(t, a)
}

// #11: a mistyped action, or a bad -o, is exit 2 before any call.
func TestIssue11_BadCommandLineIsRefusedFirst(t *testing.T) {
	a := newAPI(t)
	a.on("POST", "/machines/{id}/reboot", accepted(jobID, vmID))
	for _, args := range [][]string{
		{"vm", "lst"},
		{"vm", "strat", "web-1"},
		{"vm", "reboot", "my-vm", "-o", "xml"},
		{"foo"},
	} {
		r := gowec(t, a, args...)
		wantCode(t, r, 2)
	}
	if n := len(a.log()); n != 0 {
		t.Errorf("%d calls reached the API: %v", n, a.log())
	}
}

// #12: an empty list is [] with -o json and -o yaml, never null.
func TestIssue12_EmptyListIsAnArray(t *testing.T) {
	a := newAPI(t)
	a.on("GET", "/machines", list())
	a.on("GET", "/snapshot-policies", list())
	a.on("GET", "/volumes", list())
	for _, args := range [][]string{
		{"vm", "list", "-o", "json"},
		{"snapshot", "policy", "list", "-o", "json"},
		{"volume", "list", "-o", "json"},
	} {
		r := gowec(t, a, args...)
		wantCode(t, r, 0)
		if strings.TrimSpace(r.Out) != "[]" {
			t.Errorf("gowec %v printed %q, want []", args, strings.TrimSpace(r.Out))
		}
	}
	r := gowec(t, a, "snapshot", "policy", "list", "-o", "yaml")
	if strings.TrimSpace(r.Out) != "[]" {
		t.Errorf("-o yaml printed %q, want []", strings.TrimSpace(r.Out))
	}
}
