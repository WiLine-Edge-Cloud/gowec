//go:build integration

package integration

import (
	"net/http"
	"strings"
	"testing"
)

// volumes is an account with a stopped VM, its root disk and one data volume.
func volumes(t *testing.T) *api {
	a := newAPI(t)
	root := map[string]any{"id": rootVolID, "name": "my-vm-root", "type": "ROOT", "state": "Ready", "size_gb": 10,
		"machine_id": vmID, "machine_name": "my-vm", "zone_id": zoneID, "zone_name": "my-zone",
		"disk_offering_name": "Custom"}
	data := map[string]any{"id": dataVolID, "name": "data-1", "type": "DATADISK", "state": "Ready", "size_gb": 50,
		"machine_id": vmID, "machine_name": "my-vm", "zone_id": zoneID, "zone_name": "my-zone",
		"disk_offering_name": "s-nvme-1-50gb"}
	vm := map[string]any{"id": vmID, "name": "my-vm", "state": "Stopped", "zone_id": zoneID, "zone_name": "my-zone"}
	a.on("GET", "/volumes", list(root, data))
	a.on("GET", "/volumes/{id}", byID("volume", root, data))
	a.on("GET", "/machines", list(vm))
	a.on("GET", "/machines/{id}", byID("machine", vm))
	a.on("GET", "/zones", list(map[string]any{"id": zoneID, "name": "my-zone"}))
	a.on("POST", "/volumes/{id}/detach", accepted(jobID, ""))
	a.job(jobID, "succeeded", "")
	return a
}

// #10: detaching a boot disk is confirmed first, like a delete, because the
// VM can't start without it and attach can't put it back as a boot disk.
func TestIssue10_DetachBootDiskAsksFirst(t *testing.T) {
	a := volumes(t)

	r := gowec(t, a, "volume", "detach", "my-vm-root")
	wantCode(t, r, 2) // no terminal to ask on: it needs --yes
	wantIn(t, r.Err, "stderr", "--yes")
	if a.called("POST", "/volumes/[^/]+/detach") {
		t.Errorf("the boot disk was detached without a confirmation")
	}

	r = gowec(t, a, "volume", "detach", "my-vm-root", "--yes")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "--boot") // says how to put it back
}

// #10: a data volume still detaches without a question.
func TestIssue10_DetachDataVolumeDoesNotAsk(t *testing.T) {
	a := volumes(t)
	r := gowec(t, a, "volume", "detach", "data-1")
	wantCode(t, r, 0)
	if !a.called("POST", "/volumes/"+dataVolID+"/detach") {
		t.Errorf("data-1 was not detached")
	}
}

// #10: the boot disk can be attached back as a boot disk.
func TestIssue10_AttachBackAsBootDisk(t *testing.T) {
	a := volumes(t)
	a.on("POST", "/volumes/{id}/attach", accepted(jobID, rootVolID))
	r := gowec(t, a, "volume", "attach", "my-vm-root", "--vm", "my-vm", "--boot")
	wantCode(t, r, 0)
	var sent map[string]any
	for _, c := range a.log() {
		if c.Method == "POST" && strings.HasSuffix(c.Path, "/attach") {
			sent = c.Body
		}
	}
	if sent["as_boot_disk"] != true || sent["machine_id"] != vmID {
		t.Errorf("attach body = %v, want machine_id %s and as_boot_disk true", sent, vmID)
	}
}

// #10: deleting an attached volume says so before anything is sent, instead
// of confirming and then failing with "A value in this request isn't valid".
func TestIssue10_DeleteAttachedVolumeIsRefusedFirst(t *testing.T) {
	openIssue(t, "#42 (from #10): volume delete doesn't read the volume first, so an attached one fails after the question")
	a := volumes(t)
	a.on("DELETE", "/volumes/{id}", fail(http.StatusUnprocessableEntity, "invalid", "A value in this request isn't valid"))
	r := gowec(t, a, "volume", "delete", "data-1", "--yes")
	if r.Code == 0 {
		t.Fatalf("deleting an attached volume succeeded:\n%s", r)
	}
	if a.called("DELETE", "/volumes/.*") {
		t.Errorf("gowec sent the delete instead of saying the volume is attached")
	}
	wantIn(t, strings.ToLower(r.Err), "stderr", "attached")
}

// #10: deleting a volume id that doesn't exist fails, instead of printing
// "is deleted" and exiting 0.
func TestIssue10_DeleteUnknownVolumeIDFails(t *testing.T) {
	openIssue(t, "#42 (from #10): volume delete of an id that doesn't exist still prints \"is deleted\" and exits 0")
	a := volumes(t)
	a.on("DELETE", "/volumes/{id}", status(http.StatusOK, map[string]any{"status": "deleted"}))
	const missing = "22222222-2222-4222-8222-999999999999"
	r := gowec(t, a, "volume", "delete", missing, "--yes")
	if r.Code == 0 {
		t.Errorf("deleting a volume that doesn't exist exited 0:\n%s", r)
	}
	wantNotIn(t, r.Out, "stdout", "is deleted")
}

// #10: a fixed-size offering is not grown with --size (volume create refuses
// to size one too).
func TestIssue10_ResizeFixedOfferingWithSizeIsRefused(t *testing.T) {
	openIssue(t, "#42 (from #10): volume resize --size still grows a fixed-size offering")
	a := volumes(t)
	a.on("POST", "/volumes/{id}/resize", accepted(jobID, dataVolID))
	r := gowec(t, a, "volume", "resize", "data-1", "--size", "100", "--yes")
	if r.Code == 0 {
		t.Errorf("--size grew the fixed-size offering s-nvme-1-50gb:\n%s", r)
	}
	if a.called("POST", "/volumes/[^/]+/resize") {
		t.Errorf("gowec sent the resize for a fixed-size offering")
	}
}

// #18: volume create --vm attaches the new volume, waits for it, and says so.
func TestIssue18_CreateWithVMAttachesIt(t *testing.T) {
	a := volumes(t)
	a.on("GET", "/disk-offerings", list(map[string]any{"id": "do-custom", "name": "Custom", "custom_size": true, "is_custom": true}))
	a.on("GET", "/disks", list(map[string]any{"id": "do-custom", "name": "Custom", "custom_size": true, "is_custom": true}))
	a.on("POST", "/volumes", accepted("job-create", newVolID))
	a.job("job-create", "succeeded", newVolID)
	a.on("POST", "/volumes/{id}/attach", accepted("job-attach", newVolID))
	a.job("job-attach", "succeeded", newVolID)

	r := gowec(t, a, "volume", "create", "--name", "my-volume", "--zone", "my-zone", "--offering", "Custom",
		"--size", "10", "--vm", "my-vm", "--yes")
	wantCode(t, r, 0)
	if !a.called("POST", "/volumes/"+newVolID+"/attach") {
		t.Errorf("the new volume was not attached; calls: %v (unrouted: %v)", a.log(), a.unrouted())
	}
	wantIn(t, r.Out, "stdout", "attached to my-vm")
}

// #23: an unknown volume name lists the volumes that exist.
func TestIssue23_UnknownVolumeListsNames(t *testing.T) {
	a := volumes(t)
	r := gowec(t, a, "volume", "get", "no-such-volume")
	wantCode(t, r, 1)
	wantIn(t, r.Err, "stderr", "my-vm-root", "data-1")
	wantNotIn(t, r.Err, "stderr", "available: \n")
}

// #23: an unknown VM name lists the VMs that exist, or leaves the line out.
// The API resolves VM names itself and sends no list, so gowec leaves it out.
// (docs/commands.md still says every unknown name lists the ones that exist.)
func TestIssue23_UnknownVMHasNoEmptyList(t *testing.T) {
	a := volumes(t)
	a.on("GET", "/machines/{id}", fail(404, "unknown_machine", "No machine is called 'no-such-vm'"))
	r := gowec(t, a, "vm", "get", "no-such-vm")
	wantCode(t, r, 1)
	wantIn(t, r.Err, "stderr", "no-such-vm")
	wantNotIn(t, r.Err, "stderr", "available: \n", "available:\n")
}
