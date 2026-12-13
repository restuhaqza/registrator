package etcd

import (
	"log"
	"net"
	"net/url"
	"strconv"

	"github.com/gliderlabs/registrator/bridge"
	"github.com/gliderlabs/registrator/etcdv2"
)

func init() {
	bridge.Register(new(Factory), "etcd")
}

type Factory struct{}

func (f *Factory) New(uri *url.URL) bridge.RegistryAdapter {
	endpoint := "http://127.0.0.1:2379"
	if uri.Host != "" {
		endpoint = "http://" + uri.Host
	}

	return &EtcdAdapter{client: etcdv2.NewClient([]string{endpoint}), path: uri.Path}
}

type EtcdAdapter struct {
	client *etcdv2.Client
	path   string
}

func (r *EtcdAdapter) Ping() error {
	return r.client.Ping()
}

func (r *EtcdAdapter) syncEtcdCluster() {
	if err := r.client.SyncCluster(); err != nil {
		log.Println("etcd: sync cluster was unsuccessful:", err)
	}
}

func (r *EtcdAdapter) Register(service *bridge.Service) error {
	r.syncEtcdCluster()

	path := r.path + "/" + service.Name + "/" + service.ID
	addr := net.JoinHostPort(service.IP, strconv.Itoa(service.Port))

	err := r.client.Set(path, addr, uint64(service.TTL))
	if err != nil {
		log.Println("etcd: failed to register service:", err)
	}
	return err
}

func (r *EtcdAdapter) Deregister(service *bridge.Service) error {
	r.syncEtcdCluster()

	path := r.path + "/" + service.Name + "/" + service.ID

	err := r.client.Delete(path, false)
	if err != nil {
		log.Println("etcd: failed to deregister service:", err)
	}
	return err
}

func (r *EtcdAdapter) Refresh(service *bridge.Service) error {
	return r.Register(service)
}

func (r *EtcdAdapter) Services() ([]*bridge.Service, error) {
	return []*bridge.Service{}, nil
}
