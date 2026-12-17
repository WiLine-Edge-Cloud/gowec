//go:build integration

package integration

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// vpnWorld is a VPC with no VPN yet.
func vpnWorld(t *testing.T) *api {
	a := newAPI(t)
	vpc := map[string]any{"id": vpcID, "name": "my-vpc", "cidr": "10.1.0.0/16", "zone_id": zoneID, "zone_name": "my-zone"}
	a.on("GET", "/vpcs", list(vpc))
	a.on("GET", "/vpcs/{id}", byID("vpc", vpc))
	a.on("GET", "/vpcs/{id}/vpn", json200(map[string]any{"gateway": nil, "limits": map[string]any{}, "connections": []any{}}))
	a.on("GET", "/vpn/offices", list())
	a.on("POST", "/vpcs/{id}/vpn/gateway", accepted("job-enable", "gw-1"))
	a.job("job-enable", "succeeded", "gw-1")
	a.on("DELETE", "/vpcs/{id}/vpn/gateway", accepted("job-disable", ""))
	a.job("job-disable", "succeeded", "")
	a.on("POST", "/vpn/offices", accepted("job-office", officeID))
	a.job("job-office", "succeeded", officeID)
	a.on("DELETE", "/vpn/offices/{id}", accepted("job-office-del", ""))
	a.job("job-office-del", "succeeded", "")
	return a
}

func pskFile(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "psk")
	if err := os.WriteFile(p, []byte("a-long-shared-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// #19: with no key (no terminal, no --psk-file) connect is a usage error and
// changes nothing: the VPC's VPN stays off.
func TestIssue19_ConnectWithoutKeyChangesNothing(t *testing.T) {
	a := vpnWorld(t)
	r := gowec(t, a, "vpn", "connect", "my-vpc", "--peer", "203.0.113.1", "--ranges", "172.31.250.0/24")
	wantCode(t, r, 2)
	wantIn(t, r.Err, "stderr", "--psk-file")
	wantNoWrites(t, a)
}

// #19: when the API refuses the office, the VPN isn't turned on.
func TestIssue19_RefusedOfficeLeavesVPNOff(t *testing.T) {
	a := vpnWorld(t)
	a.on("POST", "/vpn/offices", fail(422, "invalid", "A value in this request isn't valid"))
	r := gowec(t, a, "vpn", "connect", "my-vpc", "--name", "austin", "--peer", "203.0.113.1",
		"--ranges", "172.31.250.0/24", "--psk-file", pskFile(t))
	if r.Code == 0 {
		t.Fatalf("connect succeeded though the office was refused")
	}
	if a.called("POST", "/vpcs/[^/]+/vpn/gateway") {
		t.Errorf("the VPN was turned on before the office was saved")
	}
}

// #19: when the connection itself fails, the VPN this command turned on is
// turned off again and the new office removed.
func TestIssue19_FailedConnectUndoesItsChanges(t *testing.T) {
	a := vpnWorld(t)
	a.on("POST", "/vpcs/{id}/vpn/connections", fail(422, "invalid", "The peer refused"))
	r := gowec(t, a, "vpn", "connect", "my-vpc", "--name", "austin", "--peer", "203.0.113.1",
		"--ranges", "172.31.250.0/24", "--psk-file", pskFile(t))
	if r.Code == 0 {
		t.Fatalf("connect succeeded though the connection was refused")
	}
	if !a.called("DELETE", "/vpcs/[^/]+/vpn/gateway") {
		t.Errorf("the VPN this command turned on was left on; calls: %v", a.writes())
	}
	if !a.called("DELETE", "/vpn/offices/"+officeID) {
		t.Errorf("the new office was left behind; calls: %v", a.writes())
	}
}

// aclWorld is a VPC network on the default ACL, and a second ACL.
func aclWorld(t *testing.T) *api {
	a := newAPI(t)
	net := map[string]any{"id": netID, "name": "my-network", "cidr": "10.1.1.0/24", "vpc_id": vpcID, "vpc_name": "my-vpc",
		"zone_id": zoneID, "acl_id": aclID, "acl_name": "default_allow"}
	a.on("GET", "/networks", list(net))
	a.on("GET", "/networks/{id}", byID("network", net))
	acls := []map[string]any{
		{"id": aclID, "name": "default_allow", "vpc_id": vpcID},
		{"id": acl2ID, "name": "my-acl", "vpc_id": vpcID},
	}
	a.on("GET", "/network-acls", list(acls...))
	a.on("GET", "/vpcs/{id}/network-acls", list(acls...))
	a.on("PUT", "/networks/{id}/network-acl", accepted(jobID, netID))
	a.job(jobID, "succeeded", netID)
	return a
}

// #22: there is a command to put another ACL on an existing network, and it
// asks first because it can cut traffic.
func TestIssue22_ChangeANetworksACL(t *testing.T) {
	a := aclWorld(t)

	r := gowec(t, a, "network", "--help")
	wantIn(t, r.Out, "network help", "acl")

	r = gowec(t, a, "network", "acl", "my-network", "my-acl")
	wantCode(t, r, 2) // it asks; without a terminal it needs --yes
	wantNoWrites(t, a)

	r = gowec(t, a, "network", "acl", "my-network", "my-acl", "--yes")
	wantCode(t, r, 0)
	var body map[string]any
	for _, c := range a.writes() {
		if c.Method == "PUT" && c.Path == "/networks/"+netID+"/network-acl" {
			body = c.Body
		}
	}
	if body["acl_id"] != acl2ID {
		t.Errorf("PUT /networks/%s/network-acl body = %v, want acl_id %s (unrouted: %v)", netID, body, acl2ID, a.unrouted())
	}
}

// #22: network get shows which ACL a network uses, when the API sends it.
func TestIssue22_NetworkGetShowsACL(t *testing.T) {
	a := aclWorld(t)
	r := gowec(t, a, "network", "get", "my-network")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "default_allow")
}

// #17: attaching an address in a VPC sends the VM's network, even when the VM
// is on a single one. The API answers 404 without it.
func TestIssue17_AttachSendsTheVMsNetwork(t *testing.T) {
	openIssue(t, "#17: address attach leaves the network out for a VM on a single network")
	a := newAPI(t)
	vm := map[string]any{"id": vmID, "name": "my-vm", "state": "Running",
		"addresses": []any{map[string]any{"network_id": netID, "network_name": "my-network", "ip_address": "10.1.1.5"}}}
	a.on("GET", "/machines/{id}", byID("machine", vm))
	a.on("GET", "/addresses", list(map[string]any{"id": "ip-1", "ip_address": "203.0.113.10", "vpc_id": vpcID}))
	a.on("GET", "/networks", list(map[string]any{"id": netID, "name": "my-network", "vpc_id": vpcID}))
	// Like the API: without network_id, nothing is found.
	a.on("POST", "/addresses/{id}/static-nat", func(w http.ResponseWriter, _ *http.Request, _ map[string]string, body map[string]any) {
		if body["network_id"] != netID {
			apiError(w, 404, "not_found", "Nothing with that id exists on this account.")
			return
		}
		writeJSON(w, 202, map[string]any{"job_id": jobID, "status": "pending"})
	})
	a.job(jobID, "succeeded", "")

	r := gowec(t, a, "address", "attach", "203.0.113.10", "--vm", "my-vm")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "my-vm")
}
