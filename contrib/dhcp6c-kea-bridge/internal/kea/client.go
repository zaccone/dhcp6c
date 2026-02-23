package kea

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type CARequest struct {
	Command   string   `json:"command"`
	Service   []string `json:"service,omitempty"`
	Arguments any      `json:"arguments,omitempty"`
}

type CAResponse struct {
	Result    int             `json:"result"`
	Text      string          `json:"text"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type Client struct {
	url     string
	service string
	http    *http.Client
}

func NewClient(url, service string, timeout time.Duration) *Client {
	return NewClientWithHTTPClient(url, service, &http.Client{Timeout: timeout})
}

func NewClientWithHTTPClient(url, service string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		url:     url,
		service: service,
		http:    httpClient,
	}
}

func (c *Client) ConfigGet(ctx context.Context) (json.RawMessage, error) {
	resp, err := c.call(ctx, CARequest{Command: "config-get", Service: []string{c.service}})
	if err != nil {
		return nil, err
	}
	if len(resp.Arguments) == 0 {
		return nil, fmt.Errorf("config-get: empty arguments")
	}
	return resp.Arguments, nil
}

func (c *Client) ConfigTest(ctx context.Context, candidate json.RawMessage) error {
	resp, err := c.call(ctx, CARequest{Command: "config-test", Service: []string{c.service}, Arguments: json.RawMessage(candidate)})
	if err != nil {
		return err
	}
	if resp.Result != 0 {
		return fmt.Errorf("config-test rejected: %s", resp.Text)
	}
	return nil
}

func (c *Client) ConfigSet(ctx context.Context, candidate json.RawMessage) error {
	resp, err := c.call(ctx, CARequest{Command: "config-set", Service: []string{c.service}, Arguments: json.RawMessage(candidate)})
	if err != nil {
		return err
	}
	if resp.Result != 0 {
		return fmt.Errorf("config-set rejected: %s", resp.Text)
	}
	return nil
}

func (c *Client) call(ctx context.Context, reqPayload CARequest) (CAResponse, error) {
	b, err := json.Marshal(reqPayload)
	if err != nil {
		return CAResponse{}, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(b))
	if err != nil {
		return CAResponse{}, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return CAResponse{}, fmt.Errorf("call CA: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return CAResponse{}, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return CAResponse{}, fmt.Errorf("http status %d: %s", resp.StatusCode, string(body))
	}

	var arr []CAResponse
	if err := json.Unmarshal(body, &arr); err == nil {
		if len(arr) == 0 {
			return CAResponse{}, fmt.Errorf("empty response array")
		}
		if arr[0].Result != 0 {
			return arr[0], fmt.Errorf("kea command %q failed: %s", reqPayload.Command, arr[0].Text)
		}
		return arr[0], nil
	}

	var single CAResponse
	if err := json.Unmarshal(body, &single); err != nil {
		return CAResponse{}, fmt.Errorf("parse response: %w", err)
	}
	if single.Result != 0 {
		return single, fmt.Errorf("kea command %q failed: %s", reqPayload.Command, single.Text)
	}
	return single, nil
}
