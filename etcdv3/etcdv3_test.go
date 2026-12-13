package etcdv3

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type recordedRequest struct {
	method string
	path   string
	body   map[string]string
}

func newRecorder(t *testing.T, handler func(recordedRequest) (int, string)) (*Client, *[]recordedRequest) {
	t.Helper()
	var requests []recordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := map[string]string{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("request body is not JSON: %v", err)
			}
		}
		request := recordedRequest{method: r.Method, path: r.URL.Path, body: body}
		requests = append(requests, request)
		status, response := handler(request)
		w.WriteHeader(status)
		io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	return NewClient([]string{server.URL}), &requests
}

func TestPingProbesTheV3API(t *testing.T) {
	client, requests := newRecorder(t, func(recordedRequest) (int, string) {
		return http.StatusOK, `{}`
	})

	if err := client.Ping(); err != nil {
		t.Fatalf("Ping returned an error: %v", err)
	}
	if len(*requests) != 1 || (*requests)[0].path != "/v3/kv/range" {
		t.Fatalf("requests = %+v, want one POST to /v3/kv/range", *requests)
	}
	if (*requests)[0].method != http.MethodPost {
		t.Errorf("method = %q, want POST", (*requests)[0].method)
	}
	if (*requests)[0].body["limit"] != "1" {
		t.Errorf("limit = %q, want 1", (*requests)[0].body["limit"])
	}
}

func TestPutWithLease(t *testing.T) {
	client, requests := newRecorder(t, func(recordedRequest) (int, string) {
		return http.StatusOK, `{}`
	})

	if err := client.Put("/services/web/host:web:80", "10.1.2.3:80", 42); err != nil {
		t.Fatalf("Put returned an error: %v", err)
	}
	request := (*requests)[0]
	if request.path != "/v3/kv/put" {
		t.Errorf("path = %q, want /v3/kv/put", request.path)
	}
	if key := decode(t, request.body["key"]); key != "/services/web/host:web:80" {
		t.Errorf("key = %q", key)
	}
	if value := decode(t, request.body["value"]); value != "10.1.2.3:80" {
		t.Errorf("value = %q", value)
	}
	if request.body["lease"] != "42" {
		t.Errorf("lease = %q, want 42", request.body["lease"])
	}
}

func TestPutWithoutLease(t *testing.T) {
	client, requests := newRecorder(t, func(recordedRequest) (int, string) {
		return http.StatusOK, `{}`
	})

	if err := client.Put("key", "value", 0); err != nil {
		t.Fatalf("Put returned an error: %v", err)
	}
	if _, ok := (*requests)[0].body["lease"]; ok {
		t.Errorf("lease = %q, want the field to be omitted", (*requests)[0].body["lease"])
	}
}

func TestDelete(t *testing.T) {
	client, requests := newRecorder(t, func(recordedRequest) (int, string) {
		return http.StatusOK, `{}`
	})

	if err := client.Delete("/services/web"); err != nil {
		t.Fatalf("Delete returned an error: %v", err)
	}
	if path := (*requests)[0].path; path != "/v3/kv/deleterange" {
		t.Errorf("path = %q, want /v3/kv/deleterange", path)
	}
	if key := decode(t, (*requests)[0].body["key"]); key != "/services/web" {
		t.Errorf("key = %q", key)
	}
}

func TestGrantAndRevokeLease(t *testing.T) {
	client, requests := newRecorder(t, func(request recordedRequest) (int, string) {
		if request.path == "/v3/lease/grant" {
			return http.StatusOK, `{"ID":"7668682863357704707","TTL":"30"}`
		}
		return http.StatusOK, `{}`
	})

	id, err := client.GrantLease(30)
	if err != nil {
		t.Fatalf("GrantLease returned an error: %v", err)
	}
	if id != 7668682863357704707 {
		t.Errorf("id = %d", id)
	}
	if ttl := (*requests)[0].body["TTL"]; ttl != "30" {
		t.Errorf("TTL = %q, want 30", ttl)
	}

	if err := client.RevokeLease(id); err != nil {
		t.Fatalf("RevokeLease returned an error: %v", err)
	}
	if path := (*requests)[1].path; path != "/v3/lease/revoke" {
		t.Errorf("path = %q, want /v3/lease/revoke", path)
	}
	if revokeID := (*requests)[1].body["ID"]; revokeID != "7668682863357704707" {
		t.Errorf("ID = %q", revokeID)
	}
}

func TestClientErrorsAreNotRetried(t *testing.T) {
	rejecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"code":5,"message":"etcdserver: requested lease not found"}`)
	}))
	defer rejecting.Close()

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
	}))
	defer server.Close()

	client := NewClient([]string{rejecting.URL, server.URL})
	err := client.Put("key", "value", 99)
	if err == nil {
		t.Fatal("Put succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "requested lease not found") {
		t.Errorf("error = %q, want the server's message", err)
	}
	if hits != 0 {
		t.Errorf("second endpoint handled %d requests, want 0", hits)
	}
}

func TestServerErrorsFailOver(t *testing.T) {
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
	if err := client.Delete("key"); err != nil {
		t.Fatalf("Delete returned an error: %v", err)
	}
	if hits != 1 {
		t.Errorf("second endpoint handled %d requests, want 1", hits)
	}
}

func decode(t *testing.T, value string) string {
	t.Helper()
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		t.Fatalf("value %q is not base64: %v", value, err)
	}
	return string(decoded)
}

func TestListRequestsThePrefixRange(t *testing.T) {
	client, requests := newRecorder(t, func(recordedRequest) (int, string) {
		return http.StatusOK, `{"kvs":[{"key":"L3NlcnZpY2VzL3dlYi9ob3N0OndlYjo4MA==","value":"MTAuMC4wLjE6ODA="}]}`
	})

	values, err := client.List("/services/")
	if err != nil {
		t.Fatalf("List returned an error: %v", err)
	}
	if len(values) != 1 || values[0].Key != "/services/web/host:web:80" || values[0].Value != "10.0.0.1:80" {
		t.Fatalf("values = %+v", values)
	}

	request := (*requests)[0]
	if request.path != "/v3/kv/range" {
		t.Errorf("path = %q", request.path)
	}
	if key := decode(t, request.body["key"]); key != "/services/" {
		t.Errorf("key = %q", key)
	}
	if end := decode(t, request.body["range_end"]); end != "/services/\x00" {
		t.Errorf("range_end = %q", end)
	}
}
