package skydns2

import (
	"encoding/json"
	"log"
	"net/url"
	"strconv"
	"strings"

	"github.com/restuhaqza/registrator/bridge"
	"github.com/restuhaqza/registrator/etcdv2"
)

func init() {
	bridge.Register(new(Factory), "skydns2")
}

type Factory struct{}

func (f *Factory) New(uri *url.URL) bridge.RegistryAdapter {
	urls := make([]string, 0)
	if uri.Host != "" {
		urls = append(urls, "http://"+uri.Host)
	}

	if len(uri.Path) < 2 {
		log.Fatal("skydns2: dns domain required e.g.: skydns2://<host>/<domain>")
	}

	return &Skydns2Adapter{client: etcdv2.NewClient(urls), path: domainPath(uri.Path[1:])}
}

type Skydns2Adapter struct {
	client *etcdv2.Client
	path   string
}

func (r *Skydns2Adapter) Ping() error {
	return r.client.Ping()
}

func (r *Skydns2Adapter) Register(service *bridge.Service) error {
	port := strconv.Itoa(service.Port)
	record := `{"host":"` + service.IP + `","port":` + port + `}`
	err := r.client.Set(r.servicePath(service), record, uint64(service.TTL))
	if err != nil {
		log.Println("skydns2: failed to register service:", err)
	}
	return err
}

func (r *Skydns2Adapter) Deregister(service *bridge.Service) error {
	err := r.client.Delete(r.servicePath(service), false)
	if err != nil {
		log.Println("skydns2: failed to register service:", err)
	}
	return err
}

func (r *Skydns2Adapter) Refresh(service *bridge.Service) error {
	return r.Register(service)
}

func (r *Skydns2Adapter) Services() ([]*bridge.Service, error) {
	prefix := r.path + "/"
	kvs, err := r.client.List(prefix)
	if err != nil {
		return []*bridge.Service{}, err
	}

	services := make([]*bridge.Service, 0, len(kvs))
	for _, kv := range kvs {
		relative := strings.TrimPrefix(kv.Key, prefix)
		slash := strings.LastIndex(relative, "/")
		if slash < 1 || slash == len(relative)-1 {
			log.Println("skydns2: ignoring service with an unexpected key:", kv.Key)
			continue
		}

		var record struct {
			Host string `json:"host"`
			Port int    `json:"port"`
		}
		if err := json.Unmarshal([]byte(kv.Value), &record); err != nil {
			log.Println("skydns2: ignoring service with an invalid record:", kv.Key, err)
			continue
		}

		services = append(services, &bridge.Service{
			ID:   relative[slash+1:],
			Name: relative[:slash],
			IP:   record.Host,
			Port: record.Port,
		})
	}
	return services, nil
}

func (r *Skydns2Adapter) servicePath(service *bridge.Service) string {
	return r.path + "/" + service.Name + "/" + service.ID
}

func domainPath(domain string) string {
	components := strings.Split(domain, ".")
	for i, j := 0, len(components)-1; i < j; i, j = i+1, j-1 {
		components[i], components[j] = components[j], components[i]
	}
	return "/skydns/" + strings.Join(components, "/")
}
