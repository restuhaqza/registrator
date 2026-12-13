package skydns2

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestServicesListsRecords(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/members":
			fmt.Fprintf(w, `{"members":[{"clientURLs":[%q]}]}`, server.URL)
		case "/v2/machines":
			fmt.Fprint(w, server.URL)
		case "/v2/keys/skydns/com/example":
			fmt.Fprint(w, `{"action":"get","node":{"key":"/skydns/com/example","dir":true,"nodes":[`+
				`{"key":"/skydns/com/example/redis","dir":true,"nodes":[`+
				`{"key":"/skydns/com/example/redis/redis-1","value":"{\"host\":\"10.0.0.1\",\"port\":6379}"}]}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := (&Factory{}).New(&url.URL{
		Scheme: "skydns2",
		Host:   strings.TrimPrefix(server.URL, "http://"),
		Path:   "/example.com",
	})

	services, err := adapter.Services()
	if err != nil {
		t.Fatalf("Services returned an error: %v", err)
	}
	if len(services) != 1 {
		t.Fatalf("Services returned %d services, want 1: %+v", len(services), services)
	}
	got := services[0]
	if got.ID != "redis-1" || got.Name != "redis" || got.IP != "10.0.0.1" || got.Port != 6379 {
		t.Errorf("service = %+v", got)
	}
}
