package zookeeper

import (
	"encoding/json"
	"log"
	"net/url"
	"strconv"
	"time"

	"github.com/gliderlabs/registrator/bridge"
	"github.com/go-zookeeper/zk"
)

func init() {
	bridge.Register(new(Factory), "zookeeper")
}

type Factory struct{}

func (f *Factory) New(uri *url.URL) bridge.RegistryAdapter {
	c, _, err := zk.Connect([]string{uri.Host}, (time.Second * 10))
	if err != nil {
		panic(err)
	}
	exists, _, err := c.Exists(uri.Path)
	if err != nil {
		log.Println("zookeeper: error checking if base path exists:", err)
	}
	if !exists {
		c.Create(uri.Path, []byte{}, 0, zk.WorldACL(zk.PermAll))
	}
	return &ZkAdapter{client: c, path: uri.Path}
}

type zkClient interface {
	Exists(path string) (bool, *zk.Stat, error)
	Create(path string, data []byte, flags int32, acl []zk.ACL) (string, error)
	Set(path string, data []byte, version int32) (*zk.Stat, error)
	Delete(path string, version int32) error
	Children(path string) ([]string, *zk.Stat, error)
}

type ZkAdapter struct {
	client zkClient
	path   string
}

type ZnodeBody struct {
	Name        string
	IP          string
	PublicPort  int
	PrivatePort int
	ContainerID string
	Tags        []string
	Attrs       map[string]string
}

func (r *ZkAdapter) Register(service *bridge.Service) error {
	privatePort, _ := strconv.Atoi(service.Origin.ExposedPort)
	publicPortString := strconv.Itoa(service.Port)
	acl := zk.WorldACL(zk.PermAll)
	basePath := r.path + "/" + service.Name
	if r.path == "/" {
		basePath = r.path + service.Name
	}

	if err := r.ensureBasePath(basePath, acl); err != nil {
		return err
	}

	zbody := &ZnodeBody{Name: service.Name, IP: service.IP, PublicPort: service.Port, PrivatePort: privatePort, Tags: service.Tags, Attrs: service.Attrs, ContainerID: service.Origin.ContainerHostname}
	body, err := json.Marshal(zbody)
	if err != nil {
		log.Println("zookeeper: failed to json encode service body:", err)
		return err
	}

	path := basePath + "/" + service.IP + ":" + publicPortString
	exists, _, err := r.client.Exists(path)
	if err != nil {
		log.Println("zookeeper: error checking if service exists:", err)
		return err
	}
	if exists {
		_, err = r.client.Set(path, body, -1)
	} else {
		_, err = r.client.Create(path, body, 1, acl)
		if err == zk.ErrNodeExists {
			_, err = r.client.Set(path, body, -1)
		}
	}
	if err != nil {
		log.Println("zookeeper: failed to register service at path '"+path+"':", err)
	}
	return err
}

func (r *ZkAdapter) ensureBasePath(basePath string, acl []zk.ACL) error {
	exists, _, err := r.client.Exists(basePath)
	if err != nil {
		log.Println("zookeeper: error checking if base path exists:", err)
		return err
	}
	if exists {
		return nil
	}
	if _, err := r.client.Create(basePath, []byte{}, 0, acl); err != nil && err != zk.ErrNodeExists {
		log.Println("zookeeper: failed to create base service node at path '"+basePath+"':", err)
		return err
	}
	return nil
}

func (r *ZkAdapter) Ping() error {
	_, _, err := r.client.Exists("/")
	if err != nil {
		log.Println("zookeeper: error on ping check for Exists(/):", err)
		return err
	}
	return nil
}

func (r *ZkAdapter) Deregister(service *bridge.Service) error {
	basePath := r.path + "/" + service.Name
	if r.path == "/" {
		basePath = r.path + service.Name
	}
	publicPortString := strconv.Itoa(service.Port)
	servicePortPath := basePath + "/" + service.IP + ":" + publicPortString

	if err := r.client.Delete(servicePortPath, -1); err != nil && err != zk.ErrNoNode {
		log.Println("zookeeper: failed to deregister service port entry:", err)
		return err
	}

	children, _, err := r.client.Children(basePath)
	if err != nil {
		log.Println("zookeeper: failed to list service path:", err)
		return err
	}
	if len(children) == 0 {
		if err := r.client.Delete(basePath, -1); err != nil && err != zk.ErrNoNode {
			log.Println("zookeeper: failed to delete service path:", err)
			return err
		}
	}
	return nil
}

func (r *ZkAdapter) Refresh(service *bridge.Service) error {
	return r.Register(service)
}

func (r *ZkAdapter) Services() ([]*bridge.Service, error) {
	return []*bridge.Service{}, nil
}
