package etcd

import (
	"fmt"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/gliderlabs/registrator/bridge"
	"github.com/gliderlabs/registrator/etcdv2"
	"github.com/gliderlabs/registrator/etcdv3"
)

const (
	modeUnknown = iota
	modeV2
	modeV3
)

func init() {
	f := new(Factory)
	bridge.Register(f, "etcd")
	bridge.Register(f, "etcdv3")
}

type Factory struct{}

func (f *Factory) New(uri *url.URL) bridge.RegistryAdapter {
	endpoint := "http://127.0.0.1:2379"
	if uri.Host != "" {
		endpoint = "http://" + uri.Host
	}

	adapter := &EtcdAdapter{
		path:   uri.Path,
		v2:     etcdv2.NewClient([]string{endpoint}),
		v3:     etcdv3.NewClient([]string{endpoint}),
		leases: make(map[string]int64),
	}
	if uri.Scheme == "etcdv3" {
		adapter.mode = modeV3
	}
	return adapter
}

type EtcdAdapter struct {
	mu     sync.Mutex
	path   string
	v2     *etcdv2.Client
	v3     *etcdv3.Client
	mode   int
	leases map[string]int64
}

// Ping reports whether the backend is reachable. On first use it picks the v2
// API when the server still serves it, and the v3 API otherwise.
func (r *EtcdAdapter) Ping() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	switch r.mode {
	case modeV2:
		return r.v2.Ping()
	case modeV3:
		return r.v3.Ping()
	}
	return r.detectMode()
}

func (r *EtcdAdapter) detectMode() error {
	v2Err := r.v2.Ping()
	if v2Err == nil {
		r.mode = modeV2
		log.Println("etcd: using the v2 API")
		return nil
	}

	if err := r.v3.Ping(); err != nil {
		return fmt.Errorf("etcd: neither the v2 nor the v3 API is available (v2: %v; v3: %v)", v2Err, err)
	}
	r.mode = modeV3
	log.Println("etcd: using the v3 API")
	return nil
}

func (r *EtcdAdapter) connect() error {
	if r.mode != modeUnknown {
		return nil
	}
	return r.detectMode()
}

func (r *EtcdAdapter) syncV2Cluster() {
	if err := r.v2.SyncCluster(); err != nil {
		log.Println("etcd: sync cluster was unsuccessful:", err)
	}
}

func (r *EtcdAdapter) Register(service *bridge.Service) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.connect(); err != nil {
		return err
	}

	key := r.path + "/" + service.Name + "/" + service.ID
	addr := net.JoinHostPort(service.IP, strconv.Itoa(service.Port))

	var err error
	if r.mode == modeV3 {
		err = r.registerV3(key, addr, service.TTL)
	} else {
		r.syncV2Cluster()
		err = r.v2.Set(key, addr, uint64(service.TTL))
	}

	if err != nil {
		log.Println("etcd: failed to register service:", err)
	}
	return err
}

// registerV3 stores the service with a lease that expires after the service
// TTL. A refresh grants a new lease, rewrites the key with it, and revokes the
// previous lease so at most one lease is alive per service.
func (r *EtcdAdapter) registerV3(key, value string, ttl int) error {
	var lease int64
	if ttl > 0 {
		var err error
		lease, err = r.v3.GrantLease(int64(ttl))
		if err != nil {
			return err
		}
	}

	if err := r.v3.Put(key, value, lease); err != nil {
		if lease != 0 {
			r.v3.RevokeLease(lease)
		}
		return err
	}

	if old := r.leases[key]; old != 0 && old != lease {
		if err := r.v3.RevokeLease(old); err != nil {
			log.Println("etcd: failed to revoke the previous lease:", err)
		}
	}
	if lease != 0 {
		r.leases[key] = lease
	} else {
		delete(r.leases, key)
	}
	return nil
}

func (r *EtcdAdapter) Deregister(service *bridge.Service) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.connect(); err != nil {
		return err
	}

	key := r.path + "/" + service.Name + "/" + service.ID

	var err error
	if r.mode == modeV3 {
		err = r.v3.Delete(key)
		if lease := r.leases[key]; lease != 0 {
			if revokeErr := r.v3.RevokeLease(lease); revokeErr != nil {
				log.Println("etcd: failed to revoke service lease:", revokeErr)
			}
			delete(r.leases, key)
		}
	} else {
		r.syncV2Cluster()
		err = r.v2.Delete(key, false)
	}

	if err != nil {
		log.Println("etcd: failed to deregister service:", err)
	}
	return err
}

func (r *EtcdAdapter) Refresh(service *bridge.Service) error {
	return r.Register(service)
}

func (r *EtcdAdapter) Services() ([]*bridge.Service, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.connect(); err != nil {
		return []*bridge.Service{}, err
	}

	prefix := r.path + "/"
	services := make([]*bridge.Service, 0)

	if r.mode == modeV3 {
		kvs, err := r.v3.List(prefix)
		if err != nil {
			return []*bridge.Service{}, err
		}
		for _, kv := range kvs {
			services = appendService(services, prefix, kv.Key, kv.Value)
		}
		return services, nil
	}

	r.syncV2Cluster()
	kvs, err := r.v2.List(prefix)
	if err != nil {
		return []*bridge.Service{}, err
	}
	for _, kv := range kvs {
		services = appendService(services, prefix, kv.Key, kv.Value)
	}
	return services, nil
}

func appendService(services []*bridge.Service, prefix, key, value string) []*bridge.Service {
	relative := strings.TrimPrefix(key, prefix)
	slash := strings.LastIndex(relative, "/")
	if slash < 1 || slash == len(relative)-1 {
		log.Println("etcd: ignoring service with an unexpected key:", key)
		return services
	}

	host, portString, err := net.SplitHostPort(value)
	if err != nil {
		log.Println("etcd: ignoring service with an invalid address:", key, value)
		return services
	}
	port, err := strconv.Atoi(portString)
	if err != nil {
		log.Println("etcd: ignoring service with an invalid port:", key, value)
		return services
	}

	return append(services, &bridge.Service{
		ID:   relative[slash+1:],
		Name: relative[:slash],
		IP:   host,
		Port: port,
	})
}
