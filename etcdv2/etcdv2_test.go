package etcdv2

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSet(t *testing.T) {
	var method, path, contentType, body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		contentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	client := NewClient([]string{server.URL})
	if err := client.Set("/services/web:80/host:web:80", "10.1.2.3:80", 30); err != nil {
		t.Fatalf("Set returned an error: %v", err)
	}

	if method != http.MethodPut {
		t.Errorf("method = %q, want %q", method, http.MethodPut)
	}
	if want := "/v2/keys/services/web:80/host:web:80"; path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	if contentType != "application/x-www-form-urlencoded" {
		t.Errorf("content type = %q", contentType)
	}
	if want := "ttl=30&value=10.1.2.3%3A80"; body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

func TestSetEscapesKeySegments(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
	}))
	defer server.Close()

	client := NewClient([]string{server.URL})
	if err := client.Set("/services/a b/c?d", "value", 0); err != nil {
		t.Fatalf("Set returned an error: %v", err)
	}

	if want := "/v2/keys/services/a%20b/c%3Fd"; path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
}

func TestSetWithoutTTLOmitsTheParameter(t *testing.T) {
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}))
	defer server.Close()

	client := NewClient([]string{server.URL})
	if err := client.Set("key", "value", 0); err != nil {
		t.Fatalf("Set returned an error: %v", err)
	}

	if want := "value=value"; body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

func TestDeleteRecursive(t *testing.T) {
	var method, path, recursive string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		recursive = r.URL.Query().Get("recursive")
	}))
	defer server.Close()

	client := NewClient([]string{server.URL})
	if err := client.Delete("/services/web", true); err != nil {
		t.Fatalf("Delete returned an error: %v", err)
	}

	if method != http.MethodDelete {
		t.Errorf("method = %q, want %q", method, http.MethodDelete)
	}
	if want := "/v2/keys/services/web"; path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	if recursive != "true" {
		t.Errorf("recursive = %q, want %q", recursive, "true")
	}
}

func TestRequestsFailOverToTheNextEndpoint(t *testing.T) {
	unreachable := httptest.NewServer(http.NotFoundHandler())
	unreachableURL := unreachable.URL
	unreachable.Close()

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
	}))
	defer server.Close()

	client := NewClient([]string{unreachableURL, server.URL})
	if err := client.Set("key", "value", 0); err != nil {
		t.Fatalf("Set returned an error: %v", err)
	}
	if hits != 1 {
		t.Errorf("second endpoint handled %d requests, want 1", hits)
	}
}

func TestServerErrorsAreRetriedOnTheNextEndpoint(t *testing.T) {
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "leader election in progress", http.StatusInternalServerError)
	}))
	defer failing.Close()

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
	}))
	defer server.Close()

	client := NewClient([]string{failing.URL, server.URL})
	if err := client.Set("key", "value", 0); err != nil {
		t.Fatalf("Set returned an error: %v", err)
	}
	if hits != 1 {
		t.Errorf("second endpoint handled %d requests, want 1", hits)
	}
}

func TestClientErrorsAreNotRetried(t *testing.T) {
	rejecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"errorCode":100,"message":"Key not found","cause":"/services/web"}`)
	}))
	defer rejecting.Close()

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
	}))
	defer server.Close()

	client := NewClient([]string{rejecting.URL, server.URL})
	err := client.Delete("/services/web", false)
	if err == nil {
		t.Fatal("Delete succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "Key not found: /services/web") {
		t.Errorf("error = %q, want the server's message and cause", err)
	}
	if hits != 0 {
		t.Errorf("second endpoint handled %d requests, want 0", hits)
	}
}

func TestPingRequiresTheV2API(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	client := NewClient([]string{server.URL})
	if err := client.Ping(); err == nil {
		t.Fatal("Ping succeeded against a server without the v2 API")
	}
}

func TestSyncClusterUsesMemberClientURLs(t *testing.T) {
	var memberHits int32
	member := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&memberHits, 1)
	}))
	defer member.Close()

	seed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"members":[{"name":"node1","clientURLs":["`+member.URL+`"]}]}`)
	}))
	defer seed.Close()

	client := NewClient([]string{seed.URL})
	if err := client.SyncCluster(); err != nil {
		t.Fatalf("SyncCluster returned an error: %v", err)
	}
	if err := client.Set("key", "value", 0); err != nil {
		t.Fatalf("Set returned an error: %v", err)
	}
	if memberHits != 1 {
		t.Errorf("member endpoint handled %d requests, want 1", memberHits)
	}
}

func TestSyncClusterFallsBackToMachines(t *testing.T) {
	var machinesHits int32
	member := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&machinesHits, 1)
	}))
	defer member.Close()

	seed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/machines" {
			io.WriteString(w, " "+member.URL+" , ")
			return
		}
		http.NotFound(w, r)
	}))
	defer seed.Close()

	client := NewClient([]string{seed.URL})
	if err := client.SyncCluster(); err != nil {
		t.Fatalf("SyncCluster returned an error: %v", err)
	}
	if err := client.Set("key", "value", 0); err != nil {
		t.Fatalf("Set returned an error: %v", err)
	}
	if machinesHits != 1 {
		t.Errorf("member endpoint handled %d requests, want 1", machinesHits)
	}
}

func TestListReturnsLeafValues(t *testing.T) {
	var path, query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		io.WriteString(w, `{"action":"get","node":{"key":"/services","dir":true,"nodes":[`+
			`{"key":"/services/web","dir":true,"nodes":[`+
			`{"key":"/services/web/host:web:80","value":"10.0.0.1:80"}]},`+
			`{"key":"/services/db/host:db:5432","value":"10.0.0.2:5432"}]}}`)
	}))
	defer server.Close()

	client := NewClient([]string{server.URL})
	values, err := client.List("/services")
	if err != nil {
		t.Fatalf("List returned an error: %v", err)
	}
	if path != "/v2/keys/services" || query != "recursive=true" {
		t.Errorf("request = %s?%s", path, query)
	}
	want := []KeyValue{
		{Key: "/services/web/host:web:80", Value: "10.0.0.1:80"},
		{Key: "/services/db/host:db:5432", Value: "10.0.0.2:5432"},
	}
	if len(values) != len(want) {
		t.Fatalf("values = %+v", values)
	}
	for i := range want {
		if values[i] != want[i] {
			t.Errorf("values[%d] = %+v, want %+v", i, values[i], want[i])
		}
	}
}

func TestListMissingDirectoryIsEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"errorCode":100,"message":"Key not found","cause":"/services"}`)
	}))
	defer server.Close()

	client := NewClient([]string{server.URL})
	values, err := client.List("/services")
	if err != nil {
		t.Fatalf("List returned an error for a missing directory: %v", err)
	}
	if len(values) != 0 {
		t.Errorf("values = %+v, want none", values)
	}
}
