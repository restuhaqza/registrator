package etcd

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gliderlabs/registrator/bridge"
)

type call struct {
	method string
	path   string
	body   string
}

type backend struct {
	server *httptest.Server
	calls  []call
	leases int64
	v2     bool
}

func newBackend(t *testing.T, v2 bool) *backend {
	t.Helper()
	b := &backend{v2: v2}
	b.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		b.calls = append(b.calls, call{method: r.Method, path: r.URL.Path, body: string(body)})

		switch {
		case r.URL.Path == "/v2/members":
			if !b.v2 {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"members":[{"clientURLs":[%q]}]}`, b.server.URL)
		case r.URL.Path == "/v2/machines":
			if !b.v2 {
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, b.server.URL)
		case strings.HasPrefix(r.URL.Path, "/v2/keys/"):
			w.WriteHeader(http.StatusCreated)
		case r.URL.Path == "/v3/lease/grant":
			b.leases++
			fmt.Fprintf(w, `{"ID":%q,"TTL":"30"}`, fmt.Sprint(b.leases))
		case strings.HasPrefix(r.URL.Path, "/v3/"):
			fmt.Fprint(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(b.server.Close)
	return b
}

func (b *backend) adapter(t *testing.T, scheme string) bridge.RegistryAdapter {
	t.Helper()
	host := strings.TrimPrefix(b.server.URL, "http://")
	return (&Factory{}).New(&url.URL{Scheme: scheme, Host: host, Path: "/services"})
}

func (b *backend) paths() []string {
	var paths []string
	for _, c := range b.calls {
		paths = append(paths, c.method+" "+c.path)
	}
	return paths
}

func (b *backend) find(t *testing.T, method, path string) call {
	t.Helper()
	for _, c := range b.calls {
		if c.method == method && c.path == path {
			return c
		}
	}
	t.Fatalf("%s %s was not requested; calls: %v", method, path, b.paths())
	return call{}
}

func (b *backend) has(prefix string) bool {
	for _, c := range b.calls {
		if strings.HasPrefix(c.method+" "+c.path, prefix) {
			return true
		}
	}
	return false
}

func service(ttl int) *bridge.Service {
	return &bridge.Service{
		ID:   "host:web:80",
		Name: "web",
		IP:   "127.0.0.1",
		Port: 18080,
		TTL:  ttl,
	}
}

func TestUsesV2WhenTheServerServesIt(t *testing.T) {
	b := newBackend(t, true)
	adapter := b.adapter(t, "etcd")

	if err := adapter.Ping(); err != nil {
		t.Fatalf("Ping returned an error: %v", err)
	}
	if err := adapter.Register(service(0)); err != nil {
		t.Fatalf("Register returned an error: %v", err)
	}

	put := b.find(t, http.MethodPut, "/v2/keys/services/web/host:web:80")
	if put.body != "value=127.0.0.1%3A18080" {
		t.Errorf("body = %q, want the address", put.body)
	}
	if b.has("POST /v3/") {
		t.Errorf("v3 API was used against a v2 server: %v", b.paths())
	}
}

func TestFallsBackToV3AndManagesLeases(t *testing.T) {
	b := newBackend(t, false)
	adapter := b.adapter(t, "etcd")

	if err := adapter.Ping(); err != nil {
		t.Fatalf("Ping returned an error: %v", err)
	}
	if err := adapter.Register(service(30)); err != nil {
		t.Fatalf("Register returned an error: %v", err)
	}

	grant := b.find(t, http.MethodPost, "/v3/lease/grant")
	if !strings.Contains(grant.body, `"TTL":"30"`) {
		t.Errorf("grant body = %q", grant.body)
	}
	put := b.find(t, http.MethodPost, "/v3/kv/put")
	fields := decodeBody(t, put.body)
	if fields["lease"] != "1" {
		t.Errorf("lease = %q, want 1", fields["lease"])
	}
	if decoded := decodeValue(t, fields["key"]); decoded != "/services/web/host:web:80" {
		t.Errorf("key = %q", decoded)
	}

	if err := adapter.Refresh(service(30)); err != nil {
		t.Fatalf("Refresh returned an error: %v", err)
	}
	revoked := b.find(t, http.MethodPost, "/v3/lease/revoke")
	if !strings.Contains(revoked.body, `"ID":"1"`) {
		t.Errorf("revoke body = %q, want the previous lease", revoked.body)
	}

	if err := adapter.Deregister(service(30)); err != nil {
		t.Fatalf("Deregister returned an error: %v", err)
	}
	b.find(t, http.MethodPost, "/v3/kv/deleterange")
	last := b.calls[len(b.calls)-1]
	if last.path != "/v3/lease/revoke" || !strings.Contains(last.body, `"ID":"2"`) {
		t.Errorf("last call = %+v, want revoke of lease 2", last)
	}
}

func TestEtcdv3SchemeSkipsV2(t *testing.T) {
	b := newBackend(t, true)
	adapter := b.adapter(t, "etcdv3")

	if err := adapter.Ping(); err != nil {
		t.Fatalf("Ping returned an error: %v", err)
	}
	if b.has("GET /v2/") {
		t.Errorf("v2 API was probed despite the etcdv3 scheme: %v", b.paths())
	}

	if err := adapter.Register(service(0)); err != nil {
		t.Fatalf("Register returned an error: %v", err)
	}
	put := b.find(t, http.MethodPost, "/v3/kv/put")
	if _, ok := decodeBody(t, put.body)["lease"]; ok {
		t.Errorf("a service without a TTL got a lease: %s", put.body)
	}
	if b.has("POST /v3/lease/grant") {
		t.Errorf("a lease was granted for a service without a TTL: %v", b.paths())
	}
}

func TestPingReportsBothAPIs(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	adapter := (&Factory{}).New(&url.URL{
		Scheme: "etcd",
		Host:   strings.TrimPrefix(server.URL, "http://"),
	})
	err := adapter.Ping()
	if err == nil {
		t.Fatal("Ping succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "v2") || !strings.Contains(err.Error(), "v3") {
		t.Errorf("error = %q, want both API attempts reported", err)
	}
}

func decodeBody(t *testing.T, body string) map[string]string {
	t.Helper()
	fields := map[string]string{}
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		t.Fatalf("body is not a JSON object: %v", err)
	}
	return fields
}

func decodeValue(t *testing.T, value string) string {
	t.Helper()
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		t.Fatalf("value %q is not base64: %v", value, err)
	}
	return string(decoded)
}

func TestServicesListsKeysFromV3(t *testing.T) {
	key := "/services/web/host:web:80"
	value := "127.0.0.1:18080"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/members", "/v2/machines":
			http.NotFound(w, r)
		case "/v3/kv/range":
			fmt.Fprintf(w, `{"kvs":[{"key":%q,"value":%q}]}`,
				base64.StdEncoding.EncodeToString([]byte(key)),
				base64.StdEncoding.EncodeToString([]byte(value)))
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer server.Close()

	adapter := (&Factory{}).New(&url.URL{
		Scheme: "etcd",
		Host:   strings.TrimPrefix(server.URL, "http://"),
		Path:   "/services",
	})
	if err := adapter.Ping(); err != nil {
		t.Fatalf("Ping returned an error: %v", err)
	}

	services, err := adapter.Services()
	if err != nil {
		t.Fatalf("Services returned an error: %v", err)
	}
	if len(services) != 1 {
		t.Fatalf("Services returned %d services, want 1: %+v", len(services), services)
	}
	got := services[0]
	if got.ID != "host:web:80" || got.Name != "web" || got.IP != "127.0.0.1" || got.Port != 18080 {
		t.Errorf("service = %+v", got)
	}
}

func TestServicesListsKeysFromV2(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/members":
			fmt.Fprintf(w, `{"members":[{"clientURLs":[%q]}]}`, server.URL)
		case "/v2/machines":
			fmt.Fprint(w, server.URL)
		case "/v2/keys/services":
			fmt.Fprint(w, `{"action":"get","node":{"key":"/services","dir":true,"nodes":[`+
				`{"key":"/services/web","dir":true,"nodes":[`+
				`{"key":"/services/web/host:web:80","value":"127.0.0.1:18080"}]}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := (&Factory{}).New(&url.URL{
		Scheme: "etcd",
		Host:   strings.TrimPrefix(server.URL, "http://"),
		Path:   "/services",
	})
	if err := adapter.Ping(); err != nil {
		t.Fatalf("Ping returned an error: %v", err)
	}

	services, err := adapter.Services()
	if err != nil {
		t.Fatalf("Services returned an error: %v", err)
	}
	if len(services) != 1 {
		t.Fatalf("Services returned %d services, want 1: %+v", len(services), services)
	}
	got := services[0]
	if got.ID != "host:web:80" || got.Name != "web" || got.IP != "127.0.0.1" || got.Port != 18080 {
		t.Errorf("service = %+v", got)
	}
}
