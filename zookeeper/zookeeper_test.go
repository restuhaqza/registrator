package zookeeper

import (
	"errors"
	"strings"
	"testing"

	"github.com/gliderlabs/registrator/bridge"
	"github.com/go-zookeeper/zk"
)

type fakeZK struct {
	existsFn   func(string) (bool, *zk.Stat, error)
	createFn   func(string, []byte, int32, []zk.ACL) (string, error)
	setFn      func(string, []byte, int32) (*zk.Stat, error)
	deleteFn   func(string, int32) error
	childrenFn func(string) ([]string, *zk.Stat, error)
}

func (f *fakeZK) Exists(path string) (bool, *zk.Stat, error) {
	if f.existsFn == nil {
		return false, nil, nil
	}
	return f.existsFn(path)
}

func (f *fakeZK) Create(path string, data []byte, flags int32, acl []zk.ACL) (string, error) {
	if f.createFn == nil {
		return path, nil
	}
	return f.createFn(path, data, flags, acl)
}

func (f *fakeZK) Set(path string, data []byte, version int32) (*zk.Stat, error) {
	if f.setFn == nil {
		return nil, nil
	}
	return f.setFn(path, data, version)
}

func (f *fakeZK) Delete(path string, version int32) error {
	if f.deleteFn == nil {
		return nil
	}
	return f.deleteFn(path, version)
}

func (f *fakeZK) Children(path string) ([]string, *zk.Stat, error) {
	if f.childrenFn == nil {
		return nil, nil, nil
	}
	return f.childrenFn(path)
}

func testService() *bridge.Service {
	return &bridge.Service{
		ID:     "web-1",
		Name:   "web",
		IP:     "127.0.0.1",
		Port:   18080,
		Origin: bridge.ServicePort{ExposedPort: "80", ContainerHostname: "c1"},
	}
}

func TestRegisterReturnsBasePathCreationError(t *testing.T) {
	fake := &fakeZK{
		existsFn: func(string) (bool, *zk.Stat, error) { return false, nil, nil },
		createFn: func(path string, _ []byte, _ int32, _ []zk.ACL) (string, error) {
			if path == "/base/web" {
				return "", errors.New("no quorum")
			}
			return path, nil
		},
	}

	adapter := &ZkAdapter{client: fake, path: "/base"}
	err := adapter.Register(testService())
	if err == nil || !strings.Contains(err.Error(), "no quorum") {
		t.Fatalf("Register error = %v, want the base path creation error", err)
	}
}

func TestRegisterUpdatesAnExistingServiceNode(t *testing.T) {
	updated := false
	fake := &fakeZK{
		existsFn: func(string) (bool, *zk.Stat, error) { return true, nil, nil },
		createFn: func(string, []byte, int32, []zk.ACL) (string, error) {
			return "", zk.ErrNodeExists
		},
		setFn: func(string, []byte, int32) (*zk.Stat, error) {
			updated = true
			return nil, nil
		},
	}

	adapter := &ZkAdapter{client: fake, path: "/base"}
	if err := adapter.Register(testService()); err != nil {
		t.Fatalf("Register returned an error for an existing node: %v", err)
	}
	if !updated {
		t.Error("the existing service node was not updated")
	}
}

func TestDeregisterReturnsServiceNodeDeleteError(t *testing.T) {
	fake := &fakeZK{
		deleteFn: func(path string, _ int32) error {
			if path == "/base/web/127.0.0.1:18080" {
				return errors.New("session expired")
			}
			return nil
		},
		childrenFn: func(string) ([]string, *zk.Stat, error) { return []string{}, nil, nil },
	}

	adapter := &ZkAdapter{client: fake, path: "/base"}
	err := adapter.Deregister(testService())
	if err == nil || !strings.Contains(err.Error(), "session expired") {
		t.Fatalf("Deregister error = %v, want the delete error", err)
	}
}

func TestDeregisterReturnsChildrenError(t *testing.T) {
	fake := &fakeZK{
		childrenFn: func(string) ([]string, *zk.Stat, error) {
			return nil, nil, errors.New("connection lost")
		},
	}

	adapter := &ZkAdapter{client: fake, path: "/base"}
	err := adapter.Deregister(testService())
	if err == nil || !strings.Contains(err.Error(), "connection lost") {
		t.Fatalf("Deregister error = %v, want the children error", err)
	}
}

func TestDeregisterToleratesMissingNodes(t *testing.T) {
	fake := &fakeZK{
		deleteFn:   func(string, int32) error { return zk.ErrNoNode },
		childrenFn: func(string) ([]string, *zk.Stat, error) { return []string{}, nil, nil },
	}

	adapter := &ZkAdapter{client: fake, path: "/base"}
	if err := adapter.Deregister(testService()); err != nil {
		t.Fatalf("Deregister returned an error for missing nodes: %v", err)
	}
}
