package consul

import (
	"errors"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/restuhaqza/registrator/bridge"
	consulapi "github.com/hashicorp/consul/api"
)

func init() {
	f := new(Factory)
	bridge.Register(f, "consulkv")
	bridge.Register(f, "consulkv-unix")
}

type Factory struct{}

func (f *Factory) New(uri *url.URL) bridge.RegistryAdapter {
	config := consulapi.DefaultConfig()
	path := uri.Path
	var adapterErr error

	if uri.Scheme == "consulkv-unix" {
		spl := strings.SplitN(uri.Path, ":", 2)
		if len(spl) != 2 {
			adapterErr = errors.New("consulkv-unix: expected <socket>:<prefix>, e.g. consulkv-unix:///tmp/consul.sock:/prefix")
		} else {
			config.Address, path = "unix://"+spl[0], spl[1]
		}
	} else if uri.Host != "" {
		config.Address = uri.Host
	}

	if adapterErr != nil {
		return &ConsulKVAdapter{err: adapterErr}
	}

	client, err := consulapi.NewClient(config)
	if err != nil {
		log.Fatal("consulkv: ", uri.Scheme)
	}

	adapter := &ConsulKVAdapter{client: client, path: path}
	if path == "" {
		adapter.err = errors.New("consulkv: key prefix required, e.g. consulkv://<host>/<prefix>")
	}
	return adapter
}

type ConsulKVAdapter struct {
	client *consulapi.Client
	path   string
	err    error
}

func (r *ConsulKVAdapter) servicePath(service *bridge.Service) string {
	return strings.TrimPrefix(r.path, "/") + "/" + service.Name + "/" + service.ID
}

// Ping will try to connect to consul by attempting to retrieve the current leader.
func (r *ConsulKVAdapter) Ping() error {
	if r.err != nil {
		return r.err
	}
	status := r.client.Status()
	leader, err := status.Leader()
	if err != nil {
		return err
	}
	log.Println("consulkv: current leader ", leader)

	return nil
}

func (r *ConsulKVAdapter) Register(service *bridge.Service) error {
	if r.err != nil {
		return r.err
	}
	log.Println("Register")
	path := r.servicePath(service)
	port := strconv.Itoa(service.Port)
	addr := net.JoinHostPort(service.IP, port)
	log.Printf("path: %s", path)
	_, err := r.client.KV().Put(&consulapi.KVPair{Key: path, Value: []byte(addr)}, nil)
	if err != nil {
		log.Println("consulkv: failed to register service:", err)
	}
	return err
}

func (r *ConsulKVAdapter) Deregister(service *bridge.Service) error {
	if r.err != nil {
		return r.err
	}
	path := r.servicePath(service)
	_, err := r.client.KV().Delete(path, nil)
	if err != nil {
		log.Println("consulkv: failed to deregister service:", err)
	}
	return err
}

func (r *ConsulKVAdapter) Refresh(service *bridge.Service) error {
	return nil
}

func (r *ConsulKVAdapter) Services() ([]*bridge.Service, error) {
	return []*bridge.Service{}, nil
}
