package wec

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testClient(url string) *Client {
	c := New(url, "wec_test_k_s", "gowec/test")
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

// A write is retried only with an idempotency key, and always with the same
// one, so the server replays instead of spending twice.
func TestWritesRetryOnlyWithTheSameIdempotencyKey(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if len(keys) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"job_id":"j1","status":"pending"}`))
	}))
	defer srv.Close()

	out, err := testClient(srv.URL).CreateMachine(context.Background(), DeployMachine{Name: "web-1"}, "idem-1")
	if err != nil || out.JobID != "j1" {
		t.Fatalf("create = %+v, %v", out, err)
	}
	if len(keys) != 2 || keys[0] != "idem-1" || keys[1] != "idem-1" {
		t.Fatalf("idempotency keys sent = %v", keys)
	}

	keys = nil
	_, err = testClient(srv.URL).StartMachine(context.Background(), "web-1")
	if err == nil || len(keys) != 1 {
		t.Fatalf("a write without a key was retried: %d calls, err %v", len(keys), err)
	}
}

// A dry run sends reads, so names resolve, and keeps every write back.
func TestDryRunSendsNoWrite(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		w.Write([]byte(`{"data":[],"total":0}`))
	}))
	defer srv.Close()
	c := testClient(srv.URL)
	c.DryRun = true

	if _, err := c.ListVolumes(context.Background(), ListOptions{}); err != nil {
		t.Fatalf("a read failed in a dry run: %v", err)
	}
	_, err := c.CreateMachine(context.Background(), DeployMachine{Name: "web-1"}, "idem-1")
	var dry *DryRunError
	if !errors.As(err, &dry) || dry.Method != http.MethodPost || !strings.HasSuffix(dry.URL, "/machines") {
		t.Fatalf("create in a dry run = %v", err)
	}
	if _, err := c.DeleteVolume(context.Background(), "v-1"); !errors.As(err, &dry) {
		t.Fatalf("delete in a dry run = %v", err)
	}
	if len(methods) != 1 || methods[0] != http.MethodGet {
		t.Fatalf("a dry run sent %v", methods)
	}
}

func TestErrorEnvelopeIsParsed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "hdr-id")
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error":{"code":"limit_reached","message":"No room for more.",` +
			`"request_id":"req-1","limit":10}}`))
	}))
	defer srv.Close()

	_, err := testClient(srv.URL).CreateMachine(context.Background(), DeployMachine{}, "k")
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("err = %T %v", err, err)
	}
	if apiErr.Status != 409 || apiErr.Code != "limit_reached" || apiErr.RequestID != "req-1" {
		t.Fatalf("parsed = %+v", apiErr)
	}
	if limit, _ := apiErr.Extra["limit"].(float64); limit != 10 {
		t.Fatalf("extra = %v", apiErr.Extra)
	}
}

// Scripts read lists with jq, so a list with nothing in it has to encode as
// [] and not null.
func TestAnEmptyListIsNotNil(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[],"page":1,"per_page":200,"total":0}`))
	}))
	defer srv.Close()

	vols, err := testClient(srv.URL).ListVolumes(context.Background(), ListOptions{})
	if err != nil || vols == nil || len(vols) != 0 {
		t.Fatalf("volumes = %#v, %v", vols, err)
	}
	if out, _ := json.Marshal(vols); string(out) != "[]" {
		t.Fatalf("JSON = %s", out)
	}
}
