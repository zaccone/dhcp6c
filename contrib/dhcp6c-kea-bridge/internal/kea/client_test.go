package kea

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"
)

type roundTripFn func(*http.Request) (*http.Response, error)

func (f roundTripFn) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestClientSuccess(t *testing.T) {
	hc := &http.Client{Transport: roundTripFn(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(bytes.NewBufferString(`[{"result":0,"text":"ok","arguments":{"Dhcp6":{"subnet6":[]}}}]`)),
			Header:     make(http.Header),
		}, nil
	})}
	c := NewClientWithHTTPClient("http://kea.local/", "dhcp6", hc)
	if _, err := c.ConfigGet(context.Background()); err != nil {
		t.Fatalf("config-get failed: %v", err)
	}
}

func TestClientMalformedResponse(t *testing.T) {
	hc := &http.Client{Transport: roundTripFn(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(bytes.NewBufferString(`not-json`)),
			Header:     make(http.Header),
		}, nil
	})}
	c := NewClientWithHTTPClient("http://kea.local/", "dhcp6", hc)
	if _, err := c.ConfigGet(context.Background()); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestClientNon200(t *testing.T) {
	hc := &http.Client{Timeout: 2 * time.Second, Transport: roundTripFn(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 500,
			Body:       io.NopCloser(bytes.NewBufferString(`boom`)),
			Header:     make(http.Header),
		}, nil
	})}
	c := NewClientWithHTTPClient("http://kea.local/", "dhcp6", hc)
	if _, err := c.ConfigGet(context.Background()); err == nil {
		t.Fatal("expected non-200 error")
	}
}
