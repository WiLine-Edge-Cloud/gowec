package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Without prepaid plans a VM is still created, but only after a yes, and a
// limit on the price can't be ignored.
func TestCreateWithoutPlans(t *testing.T) {
	answers := map[string]string{
		"/zones":     `{"items":[{"id":"zone-1","name":"princeton"}],"total":1}`,
		"/templates": `{"items":[{"id":"tpl-1","name":"Ubuntu"}],"total":1}`,
		"/sizes":     `{"items":[{"id":"size-1","name":"small"}],"total":1}`,
		"/disks":     `{"items":[{"id":"any","custom_size":true},{"id":"d-20","size_gb":20}],"total":2}`,
		"/networks":  `{"items":[{"id":"net-1","name":"front"}],"total":1}`,
		"/prices":    `{"offerings":[]}`,
	}
	var created string
	noPlans := `{"error":{"code":"not_found","message":"Not Found"}}`
	app, _ := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/public/v1")
		switch {
		case path == "/plans/quote":
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(noPlans))
		case path == "/machines" && r.Method == http.MethodPost:
			data, _ := io.ReadAll(r.Body)
			created = string(data)
			w.Write([]byte(`{"status":"pending","job_id":"j1","resource_id":"vm-1"}`))
		default:
			w.Write([]byte(answers[path]))
		}
	})
	app.Prompter = noTerminal{}
	create := func(more string) error {
		created = ""
		return Execute(context.Background(), app, strings.Fields(
			"vm create --name web-1 --zone princeton --template Ubuntu --size small --network front -d "+more))
	}

	var usage *UsageError
	if err := create("--disk 20"); !errors.As(err, &usage) || created != "" {
		t.Errorf("without --yes: err = %v, sent %q", err, created)
	}
	if err := create("--disk 20 --max-price 5"); !errors.As(err, &usage) || created != "" {
		t.Errorf("with --max-price: err = %v, sent %q", err, created)
	}
	if err := create("--disk 20 --yes"); err != nil || !strings.Contains(created, `"overridediskofferingid":"d-20"`) ||
		strings.Contains(created, "rootdisksize") {
		t.Errorf("20 GB: err = %v, sent %q", err, created)
	}
	if err := create("--disk 25 --yes"); err != nil ||
		!strings.Contains(created, `"overridediskofferingid":"any","rootdisksize":25`) {
		t.Errorf("25 GB: err = %v, sent %q", err, created)
	}
	noPlans = `{"error":{"code":"not_found","message":"No size is named small"}}`
	if err := create("--disk 20 --yes"); err == nil || created != "" {
		t.Errorf("a failed quote on prepaid: err = %v, sent %q", err, created)
	}
}
