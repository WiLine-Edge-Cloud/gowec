//go:build integration

package integration

import (
	"net/http"
	"testing"
)

// confirmWorld has one running VM with a public address, a network, a VPC
// with a VPN tunnel, an SSH key, a backup schedule and a snapshot schedule.
func confirmWorld(t *testing.T) *api {
	a := newAPI(t)
	vm := map[string]any{"id": vmID, "name": "my-vm", "state": "Running", "public_ip": "203.0.113.10",
		"zone_id": zoneID, "zone_name": "my-zone", "service_offering_name": "small", "backup_offering_id": "bo-1"}
	a.on("GET", "/machines", list(vm))
	a.on("GET", "/machines/{id}", func(w http.ResponseWriter, r *http.Request, v map[string]string, b map[string]any) {
		if v["id"] == vmID || v["id"] == "my-vm" {
			writeJSON(w, 200, vm)
			return
		}
		apiError(w, 404, "unknown_machine", "No machine is called '"+v["id"]+"'")
	})
	a.on("GET", "/networks", list(map[string]any{"id": netID, "name": "my-network", "cidr": "10.1.1.0/24", "vpc_id": vpcID}))
	a.on("GET", "/vpcs", list(map[string]any{"id": vpcID, "name": "my-vpc", "cidr": "10.1.0.0/16"}))
	a.on("GET", "/vpcs/{id}/vpn", json200(map[string]any{"gateway": map[string]any{"id": "gw-1"},
		"connections": []any{map[string]any{"id": "conn-1", "office": map[string]any{"name": "austin"}}}}))
	a.on("GET", "/addresses", list(map[string]any{"id": "ip-1", "ip_address": "203.0.113.10", "static_nat_machine_id": vmID}))
	a.on("GET", "/ssh-keys", list(map[string]any{"name": "laptop", "fingerprint": "aa:bb"}))
	a.on("GET", "/snapshot-policies", list(map[string]any{"id": "pol-1", "volume_id": dataVolID, "interval_type": "DAILY", "schedule": "00:03"}))
	a.on("GET", "/backup-schedules", list(map[string]any{"id": "sch-1", "machine_id": vmID, "interval_type": "DAILY"}))
	a.on("GET", "/volumes/{id}", byID("volume", map[string]any{"id": dataVolID, "name": "data-1"}))
	a.on("GET", "/sizes", list(map[string]any{"id": "so-big", "name": "big"}))
	a.on("GET", "/service-offerings", list(map[string]any{"id": "so-big", "name": "big"}))
	return a
}

// #21: commands that delete or spend look the target up before they ask, so
// an unknown one is "not found" (exit 1), not "confirm with --yes" (exit 2).
func TestIssue21_UnknownTargetIsReportedBeforeAsking(t *testing.T) {
	for _, args := range [][]string{
		{"vm", "delete", "no-such-vm"},
		{"vm", "resize", "no-such-vm", "--size", "big"},
		{"ssh-key", "delete", "no-such-key"},
		{"backup", "disable", "no-such-vm"},
		{"snapshot", "policy", "delete", "no-such-policy"},
	} {
		t.Run(args[0]+" "+args[1], func(t *testing.T) {
			a := confirmWorld(t)
			r := gowec(t, a, args...)
			wantCode(t, r, 1)
			wantNotIn(t, r.Err, "stderr", "--yes")
			wantNoWrites(t, a)
		})
	}
}

// #21: commands that cut traffic now ask, and without a terminal they need
// --yes and send nothing.
func TestIssue21_TrafficCuttersAsk(t *testing.T) {
	for _, args := range [][]string{
		{"network", "restart", "my-network"},
		{"vpc", "restart", "my-vpc"},
		{"vpn", "reset", "my-vpc", "austin"},
		{"address", "detach", "203.0.113.10"},
		{"vm", "stop", "my-vm", "--force"},
	} {
		t.Run(args[0]+" "+args[1], func(t *testing.T) {
			a := confirmWorld(t)
			r := gowec(t, a, args...)
			wantCode(t, r, 2)
			wantIn(t, r.Err, "stderr", "--yes")
			wantNoWrites(t, a)
		})
	}
}

// #21: backup schedule delete still asks before it looks the schedule up.
func TestIssue21_BackupScheduleDeleteLooksUpFirst(t *testing.T) {
	openIssue(t, "#21: backup schedule delete can't look a schedule up by its id alone")
	a := confirmWorld(t)
	r := gowec(t, a, "backup", "schedule", "delete", "no-such-schedule")
	wantCode(t, r, 1)
	wantNotIn(t, r.Err, "stderr", "--yes")
}

// #21: a global --dry-run resolves the names and prints the call it would make.
func TestIssue21_DryRun(t *testing.T) {
	openIssue(t, "#21: there is no global --dry-run")
	a := confirmWorld(t)
	r := gowec(t, a, "--dry-run", "vm", "delete", "my-vm")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "DELETE")
	wantNoWrites(t, a)
}
