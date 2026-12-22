package cli

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/WiLine-Edge-Cloud/gowec/internal/ui"
)

type noTerminal struct{}

func (noTerminal) Line(string) (string, error)   { return "", ui.ErrNotInteractive }
func (noTerminal) Secret(string) (string, error) { return "", ui.ErrNotInteractive }

// Without a terminal and without --yes, a command that cuts traffic or
// destroys something must send nothing.
func TestCommandsThatCutTrafficNeedAYes(t *testing.T) {
	answers := map[string]string{
		"/machines/web-1":    `{"id":"vm-1","name":"web-1","state":"Running"}`,
		"/networks":          `{"items":[{"id":"net-1","name":"front","vpc_id":"vpc-1"}],"total":1}`,
		"/network-acls":      `{"items":[{"id":"acl-1","name":"web-acl"}],"total":1}`,
		"/vpcs":              `{"items":[{"id":"vpc-1","name":"prod"}],"total":1}`,
		"/vpcs/vpc-1/vpn":    `{"gateway":{},"connections":[{"id":"x-1","office":{"name":"austin"}}]}`,
		"/addresses":         `{"items":[{"id":"ip-1","ip_address":"203.0.113.9","static_nat_machine_id":"vm-1"}],"total":1}`,
		"/volumes":           `{"items":[{"id":"vol-1","name":"web-1-root"}],"total":1}`,
		"/volumes/vol-1":     `{"id":"vol-1","name":"web-1-root","type":"ROOT","machine_name":"web-1"}`,
		"/ssh-keys":          `{"items":[{"name":"laptop"}],"total":1}`,
		"/snapshot-policies": `{"items":[{"id":"pol-1","volume_id":"vol-1","interval_type":"DAILY","schedule":"00:03"}],"total":1}`,
		"/buckets":           `{"items":[{"id":"b-1","name":"logs"}],"total":1}`,
		"/buckets/b-1":       `{"id":"b-1","name":"logs","size_bytes":0}`,
		"/prices":            `{"offerings":[],"bucket":{"price_per_gb_month":0.16}}`,
	}
	app, _ := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/public/v1")
		if r.Method != http.MethodGet {
			t.Errorf("%s %s was sent", r.Method, path)
		}
		if answers[path] == "" {
			t.Errorf("unexpected read: %s", path)
		}
		w.Write([]byte(answers[path]))
	})
	app.Prompter = noTerminal{}

	for _, line := range []string{
		"network restart front", "vpc restart prod", "vpn reset prod austin",
		"address detach 203.0.113.9", "vm stop web-1 --force",
		"vm delete web-1", "vm resize web-1 --size big", "backup disable web-1",
		"ssh-key delete laptop", "snapshot policy delete pol-1",
		"bucket create logs-2", "bucket delete logs",
	} {
		err := Execute(context.Background(), app, strings.Fields(line))
		var usage *UsageError
		if !errors.As(err, &usage) || !strings.Contains(err.Error(), "--yes") {
			t.Errorf("gowec %s: err = %v, want it to ask for --yes", line, err)
		}
	}
}
