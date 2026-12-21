package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A VM is created only after a yes, on the disk offering of the size asked for.
func TestCreateNeedsAYes(t *testing.T) {
	answers := map[string]string{
		"/zones":     `{"items":[{"id":"zone-1","name":"princeton"}],"total":1}`,
		"/templates": `{"items":[{"id":"tpl-1","name":"Ubuntu"}],"total":1}`,
		"/sizes":     `{"items":[{"id":"size-1","name":"small"}],"total":1}`,
		"/disks":     `{"items":[{"id":"any","custom_size":true},{"id":"d-20","size_gb":20}],"total":2}`,
		"/networks":  `{"items":[{"id":"net-1","name":"front"}],"total":1}`,
		"/prices":    `{"offerings":[]}`,
	}
	var created string
	app, _ := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/public/v1")
		switch {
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
	for _, size := range []string{"0", "-5"} {
		if err := create("--yes --disk " + size); !errors.As(err, &usage) || created != "" {
			t.Errorf("%s GB: err = %v, sent %q", size, err, created)
		}
	}
	if err := create("--disk 20 --yes"); err != nil || !strings.Contains(created, `"overridediskofferingid":"d-20"`) ||
		strings.Contains(created, "rootdisksize") {
		t.Errorf("20 GB: err = %v, sent %q", err, created)
	}
	if err := create("--disk 25 --yes"); err != nil ||
		!strings.Contains(created, `"overridediskofferingid":"any","rootdisksize":25`) {
		t.Errorf("25 GB: err = %v, sent %q", err, created)
	}
}

// User data goes out base64-encoded with every SSH key and the IP, and user
// data over the limit is refused before anything is sent.
func TestCreateSendsUserDataKeysAndIP(t *testing.T) {
	answers := map[string]string{
		"/zones":     `{"items":[{"id":"zone-1","name":"princeton"}],"total":1}`,
		"/templates": `{"items":[{"id":"tpl-1","name":"Ubuntu"}],"total":1}`,
		"/sizes":     `{"items":[{"id":"size-1","name":"small"}],"total":1}`,
		"/disks":     `{"items":[{"id":"d-20","size_gb":20}],"total":1}`,
		"/networks":  `{"items":[{"id":"net-1","name":"front","cidr":"10.1.1.0/24"}],"total":1}`,
		"/ssh-keys":  `{"items":[{"name":"laptop"},{"name":"ci"}],"total":2}`,
		"/prices":    `{"offerings":[]}`,
	}
	var created string
	requests := 0
	app, _ := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		path := strings.TrimPrefix(r.URL.Path, "/api/public/v1")
		if path == "/machines" && r.Method == http.MethodPost {
			data, _ := io.ReadAll(r.Body)
			created = string(data)
			w.Write([]byte(`{"status":"pending","job_id":"j1","resource_id":"vm-1"}`))
			return
		}
		w.Write([]byte(answers[path]))
	})
	app.Prompter = noTerminal{}
	dir := t.TempDir()
	userData := []byte("#cloud-config\nhostname: web-1\n")
	small, big := filepath.Join(dir, "small.yaml"), filepath.Join(dir, "big.yaml")
	if err := os.WriteFile(small, userData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(big, bytes.Repeat([]byte("x"), 3073), 0o600); err != nil { // 4100 once encoded
		t.Fatal(err)
	}
	create := func(more ...string) error {
		return Execute(context.Background(), app, append(strings.Fields(
			"vm create --name web-1 --zone princeton --template Ubuntu --size small --network front --disk 20 -d --yes"),
			more...))
	}

	err := create("--ssh-key", "laptop", "--ssh-key", "ci", "--ip", "10.1.1.20", "--user-data", small)
	var body struct {
		UserData  string   `json:"userdata"`
		SSHKeys   []string `json:"keypairs"`
		IPAddress string   `json:"ipaddress"`
	}
	_ = json.Unmarshal([]byte(created), &body)
	if err != nil || body.UserData != base64.StdEncoding.EncodeToString(userData) ||
		!reflect.DeepEqual(body.SSHKeys, []string{"laptop", "ci"}) || body.IPAddress != "10.1.1.20" {
		t.Errorf("err = %v, sent %q", err, created)
	}

	requests = 0
	var usage *UsageError
	if err := create("--user-data", big); !errors.As(err, &usage) || requests != 0 {
		t.Errorf("over the limit: err = %v, %d requests", err, requests)
	}
}
