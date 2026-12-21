package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// A file goes to the API base64-encoded with its name and type; one over the
// limit is refused before anything is sent.
func TestTicketAttachments(t *testing.T) {
	var requests []string
	var body []byte
	app, _ := testApp(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":7,"number":"781450","title":"Disk is slow"}`))
	})
	dir := t.TempDir()
	shot := filepath.Join(dir, "error.png")
	if err := os.WriteFile(shot, []byte("not really a png"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := Execute(context.Background(), app, []string{"ticket", "create", "--title", "Disk is slow",
		"--message", "see the screenshot", "--attach", shot})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var sent struct {
		Attachments []struct {
			Filename string `json:"filename"`
			MimeType string `json:"mime_type"`
			Data     string `json:"data"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(body, &sent); err != nil || len(sent.Attachments) != 1 {
		t.Fatalf("sent %s (%v)", body, err)
	}
	got := sent.Attachments[0]
	if got.Filename != "error.png" || got.MimeType != "image/png" ||
		got.Data != base64.StdEncoding.EncodeToString([]byte("not really a png")) {
		t.Errorf("sent attachment %+v", got)
	}

	big := filepath.Join(dir, "dump.zip")
	if err := os.WriteFile(big, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, maxAttachment+1); err != nil {
		t.Fatal(err)
	}
	requests = nil
	err = Execute(context.Background(), app, []string{"ticket", "comment", "781450", "--message", "logs",
		"--attach", big})
	var usage *UsageError
	if !errors.As(err, &usage) || len(requests) != 0 {
		t.Errorf("over the limit: err = %v, requests %v", err, requests)
	}
}
