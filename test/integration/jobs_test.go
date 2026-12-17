//go:build integration

package integration

import (
	"strings"
	"testing"
)

func jobsWorld(t *testing.T) *api {
	a := newAPI(t)
	vm := map[string]any{"id": vmID, "name": "my-vm", "state": "Running", "zone_id": zoneID, "zone_name": "my-zone"}
	a.on("GET", "/machines", list(vm))
	a.on("GET", "/machines/{id}", byID("machine", vm))
	a.on("GET", "/zones", list(map[string]any{"id": zoneID, "name": "my-zone"}))
	a.on("GET", "/vpcs", list(map[string]any{"id": vpcID, "name": "my-vpc", "cidr": "10.1.0.0/16", "zone_id": zoneID}))
	a.on("GET", "/vpcs/{id}", byID("vpc", map[string]any{"id": vpcID, "name": "my-vpc", "cidr": "10.1.0.0/16", "zone_id": zoneID}))
	a.on("GET", "/volumes", list(map[string]any{"id": dataVolID, "name": "my-volume", "type": "DATADISK", "state": "Ready"}))
	a.on("GET", "/volumes/{id}", byID("volume", map[string]any{"id": dataVolID, "name": "my-volume", "type": "DATADISK", "state": "Ready"}))
	return a
}

// #13: a failed job prints the API's error_message with its code, and no
// longer points at "the account's events", which gowec can't show.
func TestIssue13_FailedJobSaysWhy(t *testing.T) {
	a := jobsWorld(t)
	a.on("POST", "/machines/{id}/reboot", accepted(jobID, vmID))
	a.job(jobID, "failed", vmID, map[string]any{"command": "RebootVMCmd", "resource_type": "VirtualMachine",
		"error_code": 431, "error_message": "The machine couldn't be restarted."})

	r := gowec(t, a, "vm", "reboot", "my-vm")
	wantCode(t, r, 1)
	wantIn(t, r.Err, "stderr", "The machine couldn't be restarted.", "431", jobID)
	wantNotIn(t, r.Err, "stderr", "events")
}

// #13: job get shows the message, and -o json keeps it.
func TestIssue13_JobGetKeepsErrorMessage(t *testing.T) {
	a := jobsWorld(t)
	a.job(jobID, "failed", vmID, map[string]any{"error_code": 431, "error_message": "The machine couldn't be restarted."})

	r := gowec(t, a, "job", "get", jobID)
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "The machine couldn't be restarted.")

	r = gowec(t, a, "job", "get", jobID, "-o", "json")
	wantCode(t, r, 0)
	got := decodeJSON(t, r).(map[string]any)
	if got["error_message"] != "The machine couldn't be restarted." {
		t.Errorf("-o json lost error_message: %v", got)
	}
}

// #20: a create that runs as a job prints the new id with -q, even when the
// finished job doesn't carry it.
func TestIssue20_ACLCreateQuietPrintsID(t *testing.T) {
	a := jobsWorld(t)
	a.on("POST", "/network-acls", accepted(jobID, aclID))
	a.job(jobID, "succeeded", "", map[string]any{"command": "CreateNetworkACLListCmd", "resource_type": "None"})

	r := gowec(t, a, "firewall", "acl", "create", "--vpc", "my-vpc", "--name", "my-acl", "-q")
	wantCode(t, r, 0)
	if strings.TrimSpace(r.Out) != aclID {
		t.Errorf("-q printed %q, want the new ACL's id %s (unrouted: %v)", r.Out, aclID, a.unrouted())
	}
}

// #20: and -o json carries resource_id.
func TestIssue20_VPCCreateJSONHasResourceID(t *testing.T) {
	a := jobsWorld(t)
	offering := map[string]any{"id": "vpco-1", "name": "Default VPC offering"}
	a.on("GET", "/vpc-offerings", list(offering))
	a.on("GET", "/vpcs/offerings", list(offering))
	a.on("POST", "/vpcs", accepted(jobID, vpcID))
	a.job(jobID, "succeeded", "", map[string]any{"command": "CreateVPCCmd", "resource_type": "None"})

	r := gowec(t, a, "vpc", "create", "--name", "my-vpc-2", "--zone", "my-zone", "--cidr", "10.199.0.0/23",
		"--offering", "Default VPC offering", "-o", "json")
	wantCode(t, r, 0)
	if r.Code == 0 {
		got := decodeJSON(t, r).(map[string]any)
		if got["resource_id"] != vpcID {
			t.Errorf("-o json resource_id = %v, want %s", got["resource_id"], vpcID)
		}
	}
}

// #20: snapshot create names the snapshot it made.
func TestIssue20_SnapshotCreateNamesIt(t *testing.T) {
	a := jobsWorld(t)
	a.on("POST", "/snapshots", accepted(jobID, "snap-1"))
	a.job(jobID, "succeeded", "snap-1")

	r := gowec(t, a, "snapshot", "create", "my-volume", "--name", "my-snapshot")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "my-snapshot")
}
