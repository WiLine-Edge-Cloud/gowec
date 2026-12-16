package cli

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// Without prepaid there is no price route, and an address can still be
// allocated. A real failure to price it must stop before anything is bought.
func TestAllocateGoesOnOnlyWhenThereIsNoPriceRoute(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		allocated  bool
	}{
		{"no route", `{"error":{"code":"method_not_allowed","message":"Method Not Allowed"}}`, 405, true},
		{"not found", `{"error":{"code":"not_found","message":"Nothing with that id exists on this account."}}`, 404, false},
	} {
		allocated := false
		app, _ := testApp(t, func(w http.ResponseWriter, r *http.Request) {
			switch strings.TrimPrefix(r.URL.Path, "/api/public/v1") {
			case "/vpcs":
				w.Write([]byte(`{"items":[{"id":"vpc-1","name":"prod"}],"total":1}`))
			case "/addresses/quote":
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			case "/addresses":
				allocated = r.Method == http.MethodPost
				w.Write([]byte(`{"status":"pending","job_id":"j1","resource_id":"ip-1"}`))
			}
		})
		err := Execute(context.Background(), app, []string{"address", "allocate", "--vpc", "prod", "--yes", "-d"})
		if allocated != tc.allocated || (err == nil) != tc.allocated {
			t.Errorf("%s: allocated = %v, err = %v", tc.name, allocated, err)
		}
	}
}
