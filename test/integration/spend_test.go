//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

// The commands that cost money: vm create, volume create, address allocate,
// backup enable and lb create. gowec is postpaid only (#44), so they say what
// is billed and ask. Without a yes nothing is sent; with it one call goes out,
// carrying an Idempotency-Key. No plan, wallet or quote route is ever called.

const (
	tmplID = "aaaaaaaa-aaaa-4aaa-8aaa-111111111111"
	sizeID = "bbbbbbbb-bbbb-4bbb-8bbb-111111111111"
)

var prepaidRoute = regexp.MustCompile(`/(plans|wallet|quote|launches|bundles|upgrade)`)

// onlyPostpaid fails when gowec called a prepaid route, or a route the fake
// API doesn't have.
func onlyPostpaid(t *testing.T, a *api) {
	t.Helper()
	for _, c := range a.log() {
		if prepaidRoute.MatchString(c.Path) {
			t.Errorf("a prepaid route was called: %s", c)
		}
	}
	if u := a.unrouted(); len(u) > 0 {
		t.Errorf("calls to routes the fake API doesn't have: %v", u)
	}
}

// spendWorld is an account with one of everything a create needs, and the
// price of its one size: $7.50 a month.
func spendWorld(t *testing.T) *api {
	a := newAPI(t)
	vm := map[string]any{"id": vmID, "name": "my-vm", "state": "Running", "zone_id": zoneID, "zone_name": "my-zone"}
	disks := list(
		map[string]any{"id": "disk-20", "name": "20 GB", "size_gb": 20, "custom_size": false},
		map[string]any{"id": "disk-custom", "name": "Custom", "size_gb": 0, "custom_size": true})
	a.on("GET", "/zones", list(map[string]any{"id": zoneID, "name": "my-zone"}))
	a.on("GET", "/templates", list(map[string]any{"id": tmplID, "name": "Ubuntu 24.04 LTS", "zone_id": zoneID}))
	a.on("GET", "/sizes", list(map[string]any{"id": sizeID, "name": "small", "cpu_count": 1, "memory_mb": 512}))
	a.on("GET", "/disks", disks)
	a.on("GET", "/disk-offerings", disks)
	a.on("GET", "/networks", list(map[string]any{"id": netID, "name": "my-network", "zone_id": zoneID, "vpc_id": vpcID}))
	a.on("GET", "/vpcs", list(map[string]any{"id": vpcID, "name": "my-vpc", "zone_id": zoneID}))
	a.on("GET", "/vpcs/{id}", byID("vpc", map[string]any{"id": vpcID, "name": "my-vpc", "zone_id": zoneID}))
	a.on("GET", "/machines", list(vm))
	a.on("GET", "/machines/{id}", byID("machine", vm))
	a.on("GET", "/backup-offerings", list(map[string]any{"id": "bo-1", "name": "Daily", "zone_id": zoneID}))
	a.on("GET", "/prices", json200(map[string]any{"offerings": []any{map[string]any{
		"city": "my-zone", "price_per_hour": 0.0104, "price_per_month": 7.5,
		"cloudstack_offering": map[string]any{"id": sizeID, "name": "small", "cpunumber": 1, "memory": 512}}}}))
	return a
}

var vmCreate = []string{"vm", "create", "--name", "web-9", "--zone", "my-zone", "--template", "Ubuntu 24.04 LTS",
	"--size", "small", "--disk", "20", "--network", "my-network"}

// vmCreateWith returns vmCreate with one flag's value replaced, and --yes.
func vmCreateWith(flag, value string) []string {
	args := append([]string{}, vmCreate...)
	for i, a := range args {
		if a == flag {
			args[i+1] = value
			return append(args, "--yes")
		}
	}
	panic("vmCreate has no " + flag)
}

// Without a yes and without a terminal, vm create shows the name and the
// size's price, says it needs --yes, and sends nothing.
func TestSpend_VMCreateWithoutYesSendsNothing(t *testing.T) {
	a := spendWorld(t)
	a.on("POST", "/machines", accepted(jobID, vmID))
	r := gowec(t, a, vmCreate...)
	wantCode(t, r, 2)
	wantNoWrites(t, a)
	wantIn(t, r.Err, "stderr", "--yes", "7.5", "web-9")
	onlyPostpaid(t, a)
}

// With --yes, vm create sends one POST /machines with an Idempotency-Key and
// the ids of what was named. Each run of the command has its own key.
func TestSpend_VMCreateSendsOneKeyedCall(t *testing.T) {
	var keys []string
	for i := 0; i < 2; i++ {
		a := spendWorld(t)
		a.on("POST", "/machines", accepted(jobID, vmID))
		a.job(jobID, "succeeded", vmID)
		r := gowec(t, a, append(vmCreate, "--yes")...)
		wantCode(t, r, 0)
		w := a.writes()
		if len(w) != 1 || w[0].Method != "POST" || w[0].Path != "/machines" {
			t.Fatalf("want one POST /machines, got %v", w)
		}
		if w[0].IdemKey == "" {
			t.Errorf("the paid call carries no Idempotency-Key")
		}
		keys = append(keys, w[0].IdemKey)
		body := fmt.Sprint(w[0].Body)
		for _, id := range []string{zoneID, tmplID, sizeID, netID, "disk-20", "web-9"} {
			if !strings.Contains(body, id) {
				t.Errorf("the body lacks %s: %s", id, body)
			}
		}
		if strings.Contains(body, "disk-custom") {
			t.Errorf("a 20 GB disk exists, but the custom one was sent: %s", body)
		}
		onlyPostpaid(t, a)
	}
	if keys[0] == keys[1] {
		t.Errorf("two runs used the same Idempotency-Key %q", keys[0])
	}
}

// A disk size with no fixed offering goes out as the custom one, with its size.
func TestSpend_VMCreateCustomDisk(t *testing.T) {
	a := spendWorld(t)
	a.on("POST", "/machines", accepted(jobID, vmID))
	a.job(jobID, "succeeded", vmID)
	r := gowec(t, a, vmCreateWith("--disk", "35")...)
	wantCode(t, r, 0)
	w := a.writes()
	if len(w) != 1 {
		t.Fatalf("want one write, got %v", w)
	}
	body := fmt.Sprint(w[0].Body)
	if !strings.Contains(body, "disk-custom") || !strings.Contains(body, "35") {
		t.Errorf("want the custom disk with 35 GB: %s", body)
	}
}

// A disk of 0 GB or less is refused before anything reaches the API.
func TestSpend_VMCreateBadDiskIsRefusedFirst(t *testing.T) {
	for _, d := range []string{"0", "-5"} {
		a := spendWorld(t)
		r := gowec(t, a, vmCreateWith("--disk", d)...)
		wantCode(t, r, 2)
		if n := len(a.log()); n != 0 {
			t.Errorf("--disk %s: %d calls reached the API: %v", d, n, a.log())
		}
	}
}

// A size that doesn't exist fails before the paid call.
func TestSpend_VMCreateUnknownSizeSendsNothing(t *testing.T) {
	a := spendWorld(t)
	a.on("POST", "/machines", accepted(jobID, vmID))
	r := gowec(t, a, vmCreateWith("--size", "no-such-size")...)
	if r.Code == 0 {
		t.Errorf("an unknown size was accepted")
	}
	wantNoWrites(t, a)
}

// A 503 that isn't the API's own answer is retried once, with the same key,
// so the VM can't be created twice.
func TestSpend_RetryKeepsTheKey(t *testing.T) {
	a := spendWorld(t)
	var n atomic.Int32
	a.on("POST", "/machines", func(w http.ResponseWriter, _ *http.Request, _ map[string]string, _ map[string]any) {
		if n.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		writeJSON(w, 202, map[string]any{"job_id": jobID, "status": "pending", "resource_id": vmID})
	})
	a.job(jobID, "succeeded", vmID)
	r := gowec(t, a, append(vmCreate, "--yes")...)
	wantCode(t, r, 0)
	w := a.writes()
	if len(w) != 2 {
		t.Fatalf("want the POST and one retry, got %d: %v", len(w), w)
	}
	if w[0].IdemKey == "" || w[0].IdemKey != w[1].IdemKey {
		t.Errorf("the retry changed the Idempotency-Key: %q then %q", w[0].IdemKey, w[1].IdemKey)
	}
}

// What the API refuses is never sent a second time.
func TestSpend_RefusalIsNotSentAgain(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{{402, "payment_required"}, {409, "conflict"}, {422, "validation_error"}, {500, "internal_error"}} {
		a := spendWorld(t)
		a.on("POST", "/machines", fail(tc.status, tc.code, "Refused."))
		r := gowec(t, a, append(vmCreate, "--yes")...)
		if r.Code == 0 {
			t.Errorf("%d: exit 0 after a refusal", tc.status)
		}
		if w := a.writes(); len(w) != 1 {
			t.Errorf("%d: want exactly one POST, got %d: %v", tc.status, len(w), w)
		}
	}
}

// The other commands that cost money follow the same rule: nothing is sent
// without a yes, and one keyed call with it.
func TestSpend_OtherPaidCommands(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		path  string
		setup func(a *api)
	}{
		{"volume create", []string{"volume", "create", "--name", "data-9", "--zone", "my-zone", "--offering", "20 GB"},
			"/volumes", func(a *api) {
				a.on("GET", "/volumes", list())
				a.on("POST", "/volumes", accepted(jobID, newVolID))
				a.job(jobID, "succeeded", newVolID)
			}},
		{"address allocate", []string{"address", "allocate", "--vpc", "my-vpc"},
			"/addresses", func(a *api) {
				a.on("GET", "/addresses", list())
				a.on("POST", "/addresses", accepted(jobID, "ip-9"))
				a.job(jobID, "succeeded", "ip-9")
			}},
		{"backup enable", []string{"backup", "enable", "my-vm"},
			"/machines/" + vmID + "/backup-offering", func(a *api) {
				a.on("POST", "/machines/{id}/backup-offering", accepted(jobID, vmID))
				a.job(jobID, "succeeded", vmID)
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := spendWorld(t)
			tc.setup(a)
			r := gowec(t, a, tc.args...)
			wantCode(t, r, 2)
			wantNoWrites(t, a)
			wantIn(t, r.Err, "stderr", "--yes")
			onlyPostpaid(t, a)

			a = spendWorld(t)
			tc.setup(a)
			r = gowec(t, a, append(tc.args, "--yes")...)
			wantCode(t, r, 0)
			w := a.writes()
			if len(w) != 1 || w[0].Method != "POST" || w[0].Path != tc.path {
				t.Fatalf("want one POST %s, got %v (unrouted: %v)", tc.path, w, a.unrouted())
			}
			if w[0].IdemKey == "" {
				t.Errorf("the paid call carries no Idempotency-Key")
			}
			onlyPostpaid(t, a)
		})
	}
}

// A load balancer reserves an address, which is billed, so lb create follows
// the same rule. It answers with an operation, and -d stops there.
func TestSpend_LBCreate(t *testing.T) {
	create := []string{"lb", "create", "web", "--vpc", "my-vpc", "--subnet", "my-network", "--listener", "80:8080"}
	path := "/vpcs/" + vpcID + "/load-balancers"
	world := func() *api {
		a := spendWorld(t)
		a.on("POST", "/vpcs/{id}/load-balancers", status(202, map[string]any{
			"load_balancer_id": "lb-9", "operation": map[string]any{"operation_id": "op-9", "status": "pending"}}))
		return a
	}
	a := world()
	r := gowec(t, a, create...)
	wantCode(t, r, 2)
	wantNoWrites(t, a)
	wantIn(t, r.Err, "stderr", "--yes")
	onlyPostpaid(t, a)

	a = world()
	r = gowec(t, a, append(create, "--yes", "-d")...)
	wantCode(t, r, 0)
	w := a.writes()
	if len(w) != 1 || w[0].Method != "POST" || w[0].Path != path {
		t.Fatalf("want one POST %s, got %v (unrouted: %v)", path, w, a.unrouted())
	}
	if w[0].IdemKey == "" {
		t.Errorf("the paid call carries no Idempotency-Key")
	}
	onlyPostpaid(t, a)
}

// #44: vm list reads no plan and shows no PRICE or RENEWAL column.
func TestPostpaid_VMListCallsNoPrepaidRoute(t *testing.T) {
	a := spendWorld(t)
	a.on("GET", "/usage/machines", json200(map[string]any{"machines": []any{}}))
	a.on("GET", "/volumes", list())
	r := gowec(t, a, "vm", "list")
	wantCode(t, r, 0)
	wantIn(t, r.Out, "stdout", "my-vm")
	wantNotIn(t, r.Out, "stdout", "PRICE", "RENEWAL")
	onlyPostpaid(t, a)
}

// #44: the prepaid commands and flags are gone. They are usage errors, and
// nothing reaches the API.
func TestPostpaid_RemovedCommandsReachNothing(t *testing.T) {
	a := spendWorld(t)
	for _, args := range [][]string{{"plan", "list"}, {"wallet", "show"}, {"bundle", "list"}, {"launch", "list"},
		{"upgrade", "my-vm"}, append(append([]string{}, vmCreate...), "--max-price", "10"),
		append(append([]string{}, vmCreate...), "--term", "12")} {
		r := gowec(t, a, args...)
		wantCode(t, r, 2)
	}
	if n := len(a.log()); n != 0 {
		t.Errorf("%d calls reached the API: %v", n, a.log())
	}
}
