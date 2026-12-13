// Package etcdv3 is a minimal client for the etcd v3 HTTP JSON gateway.
//
// It covers only what registrator needs: putting and deleting keys, grants and
// revocations for keys that expire, and a readiness check. Using the gateway
// keeps the official gRPC client, and its dependency tree, out of the build.
package etcdv3

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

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

// Ping checks that the etcd v3 API is answering.
func (c *Client) Ping() error {
	return c.post("/v3/kv/range", map[string]string{
		"key":       encode([]byte{0}),
		"range_end": encode([]byte{0, 0}),
		"limit":     "1",
	}, nil)
}

// Put stores value at key. A lease of zero stores the key without expiry.
func (c *Client) Put(key, value string, lease int64) error {
	body := map[string]string{
		"key":   encode([]byte(key)),
		"value": encode([]byte(value)),
	}
	if lease != 0 {
		body["lease"] = strconv.FormatInt(lease, 10)
	}
	return c.post("/v3/kv/put", body, nil)
}

// Delete removes key.
func (c *Client) Delete(key string) error {
	return c.post("/v3/kv/deleterange", map[string]string{
		"key": encode([]byte(key)),
	}, nil)
}

// KeyValue is one key and its stored value.
type KeyValue struct {
	Key   string
	Value string
}

// List returns every value whose key starts with prefix.
func (c *Client) List(prefix string) ([]KeyValue, error) {
	var response struct {
		KVs []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"kvs"`
	}
	body := map[string]string{
		"key":       encode([]byte(prefix)),
		"range_end": encode([]byte(prefix + "\x00")),
	}
	if err := c.post("/v3/kv/range", body, &response); err != nil {
		return nil, err
	}

	values := make([]KeyValue, 0, len(response.KVs))
	for _, kv := range response.KVs {
		key, err := decodeString(kv.Key)
		if err != nil {
			return nil, err
		}
		value, err := decodeString(kv.Value)
		if err != nil {
			return nil, err
		}
		values = append(values, KeyValue{Key: key, Value: value})
	}
	return values, nil
}

// GrantLease creates a lease that expires after ttl seconds and returns its ID.
func (c *Client) GrantLease(ttl int64) (int64, error) {
	var response struct {
		ID string `json:"ID"`
	}
	body := map[string]string{"TTL": strconv.FormatInt(ttl, 10)}
	if err := c.post("/v3/lease/grant", body, &response); err != nil {
		return 0, err
	}
	id, err := strconv.ParseInt(response.ID, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("etcd: invalid lease ID %q", response.ID)
	}
	return id, nil
}

// RevokeLease removes a lease and every key attached to it.
func (c *Client) RevokeLease(id int64) error {
	return c.post("/v3/lease/revoke", map[string]string{
		"ID": strconv.FormatInt(id, 10),
	}, nil)
}

// post sends a JSON request to each endpoint until one answers. Server errors
// and network errors move on to the next endpoint; other responses are returned.
func (c *Client) post(path string, body any, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}

	c.mu.Lock()
	endpoints := append([]string(nil), c.endpoints...)
	c.mu.Unlock()
	if len(endpoints) == 0 {
		return errors.New("etcd: no endpoints configured")
	}

	var lastErr error
	for _, endpoint := range endpoints {
		response, retry, err := c.request(endpoint+path, payload)
		if err != nil {
			lastErr = err
			if !retry {
				break
			}
			continue
		}
		if out != nil {
			if err := json.Unmarshal(response, out); err != nil {
				return err
			}
		}
		return nil
	}
	return lastErr
}

func (c *Client) request(url string, payload []byte) (body []byte, retry bool, err error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "application/json")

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
	return nil, resp.StatusCode >= 500,
		fmt.Errorf("etcd: POST %s: %s: %s", url, resp.Status, errorMessage(body))
}

func encode(value []byte) string {
	return base64.StdEncoding.EncodeToString(value)
}

func decodeString(value string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return "", fmt.Errorf("etcd: invalid base64 value %q", value)
	}
	return string(decoded), nil
}

func errorMessage(body []byte) string {
	var response struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &response) == nil {
		if response.Message != "" {
			return response.Message
		}
		if response.Error != "" {
			return response.Error
		}
	}
	return strings.TrimSpace(string(body))
}
