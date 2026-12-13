package consul

import (
	"net/url"
	"strings"
	"testing"

	"github.com/restuhaqza/registrator/bridge"
)

func TestMissingPrefixReturnsError(t *testing.T) {
	adapter := (&Factory{}).New(&url.URL{Scheme: "consulkv", Host: "127.0.0.1:1"})

	err := adapter.Register(&bridge.Service{Name: "web", ID: "web-1"})
	if err == nil {
		t.Fatal("Register succeeded without a key prefix")
	}
	if !strings.Contains(err.Error(), "prefix") {
		t.Errorf("error = %q, want it to mention the missing prefix", err)
	}

	if err := adapter.Ping(); err == nil || !strings.Contains(err.Error(), "prefix") {
		t.Errorf("Ping error = %v, want the same prefix error", err)
	}
}

func TestMalformedUnixURIReturnsError(t *testing.T) {
	adapter := (&Factory{}).New(&url.URL{Scheme: "consulkv-unix", Path: "/tmp/consul.sock"})

	err := adapter.Register(&bridge.Service{Name: "web", ID: "web-1"})
	if err == nil {
		t.Fatal("Register succeeded without a prefix separator")
	}
	if !strings.Contains(err.Error(), "consulkv-unix") {
		t.Errorf("error = %q, want it to name the URI form", err)
	}
}
