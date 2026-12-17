package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The API needs the network to attach an address in a VPC, and answers 404
// without it, even for a VM on a single network: gowec sends the VM's only
// network in the address's VPC.
func TestAttachSendsTheVMsNetworkInTheAddressesVPC(t *testing.T) {
	for _, tc := range []struct {
		name, machine, want string
	}{
		{"one network", `{"id":"vm-1","name":"web-1","addresses":[{"network_id":"net-1"}]}`, "net-1"},
		{"two networks, one in the VPC", `{"id":"vm-1","name":"web-1","addresses":[{"network_id":"net-9"},{"network_id":"net-1"}]}`, "net-1"},
		{"two networks in the VPC", `{"id":"vm-1","name":"web-1","addresses":[{"network_id":"net-1"},{"network_id":"net-2"}]}`, ""},
	} {
		var sent map[string]string
		app, _ := testApp(t, func(w http.ResponseWriter, r *http.Request) {
			switch strings.TrimPrefix(r.URL.Path, "/api/public/v1") {
			case "/addresses":
				w.Write([]byte(`{"items":[{"id":"ip-1","ip_address":"203.0.113.10","vpc_id":"vpc-1"}],"total":1}`))
			case "/machines/web-1":
				w.Write([]byte(tc.machine))
			case "/networks":
				w.Write([]byte(`{"items":[{"id":"net-1","name":"front","vpc_id":"vpc-1"},{"id":"net-2","name":"back","vpc_id":"vpc-1"},{"id":"net-9","name":"other","vpc_id":"vpc-9"}],"total":3}`))
			case "/addresses/ip-1/static-nat":
				data, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(data, &sent)
				w.Write([]byte(`{"status":"succeeded"}`))
			default:
				t.Errorf("%s: unexpected call %s %s", tc.name, r.Method, r.URL.Path)
			}
		})
		if err := Execute(context.Background(), app, []string{"address", "attach", "203.0.113.10", "--vm", "web-1"}); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if sent["machine_id"] != "vm-1" || sent["network_id"] != tc.want {
			t.Errorf("%s: sent %v, want machine_id vm-1 and network_id %q", tc.name, sent, tc.want)
		}
	}
}
