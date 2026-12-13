// Package etcdv2 is a minimal client for the etcd v2 HTTP API.
//
// It replaces github.com/coreos/go-etcd, which is no longer maintained, and
// implements only what registrator needs: setting and deleting keys, checking
// that the server answers, and discovering the other cluster members.
package etcdv2

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const apiVersion = "/v2"

type Client struct {
	mu        sync.Mutex
	endpoints []string
	http      *http.Client
}

// NewClient returns a client for the given etcd endpoints, such as
// "http://127.0.0.1:2379".
func NewClient(endpoints []string) *Client {
	return &Client{
		endpoints: endpoints,
		http:      &http.Client{Timeout: 10 * time.Second},
	}
}

// Ping checks that the etcd v2 API is answering. Servers that removed the v2
// API, such as etcd 3.6 and later, fail this check.
func (c *Client) Ping() error {
	return c.SyncCluster()
}

// Set creates or updates the value stored at key, with an optional TTL in
// seconds. A TTL of zero stores the value without expiry.
func (c *Client) Set(key, value string, ttl uint64) error {
	form := url.Values{"value": {value}}
	if ttl > 0 {
		form.Set("ttl", strconv.FormatUint(ttl, 10))
	}
	_, err := c.do(http.MethodPut, keyPath(key), form.Encode())
	return err
}

// KeyValue is one key and its stored value.
type KeyValue struct {
	Key   string
	Value string
}

// List returns every value stored under dir, recursively. A directory that
// does not exist produces an empty list.
func (c *Client) List(dir string) ([]KeyValue, error) {
	body, err := c.do(http.MethodGet, keyPath(dir)+"?recursive=true", "")
	if err != nil {
		var status *StatusError
		if errors.As(err, &status) && status.Code == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}

	var response struct {
		Node *node `json:"node"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}

	var values []KeyValue
	var walk func(*node)
	walk = func(n *node) {
		if n == nil {
			return
		}
		if n.Value != nil {
			values = append(values, KeyValue{Key: n.Key, Value: *n.Value})
		}
		for _, child := range n.Nodes {
			walk(child)
		}
	}
	walk(response.Node)
	return values, nil
}

type node struct {
	Key   string  `json:"key"`
	Value *string `json:"value"`
	Nodes []*node `json:"nodes"`
}

// Delete removes key. When recursive is true, a directory and everything
// below it is removed.
func (c *Client) Delete(key string, recursive bool) error {
	p := keyPath(key)
	if recursive {
		p += "?recursive=true"
	}
	_, err := c.do(http.MethodDelete, p, "")
	return err
}

// SyncCluster asks the server for the cluster member list and makes those
// endpoints the client's endpoints.
func (c *Client) SyncCluster() error {
	body, membersErr := c.do(http.MethodGet, apiVersion+"/members", "")
	if membersErr == nil {
		var members struct {
			Members []struct {
				ClientURLs []string `json:"clientURLs"`
			} `json:"members"`
		}
		if err := json.Unmarshal(body, &members); err != nil {
			return err
		}
		var endpoints []string
		for _, member := range members.Members {
			endpoints = append(endpoints, member.ClientURLs...)
		}
		if len(endpoints) == 0 {
			return errors.New("etcd: the member list is empty")
		}
		c.setEndpoints(endpoints)
		return nil
	}

	// etcd releases before 0.5 returned the member list as a comma separated
	// list of client URLs.
	body, err := c.do(http.MethodGet, apiVersion+"/machines", "")
	if err != nil {
		return membersErr
	}
	var endpoints []string
	for _, endpoint := range strings.Split(strings.TrimSpace(string(body)), ",") {
		if endpoint = strings.TrimSpace(endpoint); endpoint != "" {
			endpoints = append(endpoints, endpoint)
		}
	}
	if len(endpoints) == 0 {
		return errors.New("etcd: the machine list is empty")
	}
	c.setEndpoints(endpoints)
	return nil
}

func (c *Client) setEndpoints(endpoints []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.endpoints = endpoints
}

// do sends a request to each endpoint until one answers. Server errors and
// network errors move on to the next endpoint; other responses are returned.
func (c *Client) do(method, path, form string) ([]byte, error) {
	c.mu.Lock()
	endpoints := append([]string(nil), c.endpoints...)
	c.mu.Unlock()

	if len(endpoints) == 0 {
		return nil, errors.New("etcd: no endpoints configured")
	}

	var lastErr error
	for _, endpoint := range endpoints {
		body, retry, err := c.request(method, endpoint+path, form)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			break
		}
	}
	return nil, lastErr
}

func (c *Client) request(method, url, form string) (body []byte, retry bool, err error) {
	var payload io.Reader
	if form != "" {
		payload = strings.NewReader(form)
	}
	req, err := http.NewRequest(method, url, payload)
	if err != nil {
		return nil, false, err
	}
	if form != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()

	body, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, true, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return body, false, nil
	}
	message := fmt.Sprintf("etcd: %s %s: %s: %s", method, url, resp.Status, errorMessage(body))
	return nil, resp.StatusCode >= 500, &StatusError{Code: resp.StatusCode, Message: message}
}

// StatusError reports a non-2xx response from etcd.
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string {
	return e.Message
}

func keyPath(key string) string {
	parts := strings.Split(strings.Trim(key, "/"), "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return apiVersion + "/keys/" + strings.Join(parts, "/")
}

func errorMessage(body []byte) string {
	var response struct {
		Message string `json:"message"`
		Cause   string `json:"cause"`
	}
	if json.Unmarshal(body, &response) == nil && response.Message != "" {
		if response.Cause != "" {
			return response.Message + ": " + response.Cause
		}
		return response.Message
	}
	return strings.TrimSpace(string(body))
}
