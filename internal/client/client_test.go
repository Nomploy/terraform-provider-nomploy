package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGetAndPost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "k" {
			t.Errorf("missing x-api-key")
		}
		switch r.URL.Path {
		case "/api/project.one":
			if r.Method != http.MethodGet || r.URL.Query().Get("projectId") != "p 1" {
				t.Errorf("bad GET: %s %s", r.Method, r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"name":"demo"}`))
		case "/api/project.create":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if r.Method != http.MethodPost || body["name"] != "demo" {
				t.Errorf("bad POST: %s %v", r.Method, body)
			}
			_, _ = w.Write([]byte(`{"project":{"projectId":"p1"}}`))
		case "/api/project.remove":
			// Empty body on success must not be a decode error.
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Project not found"}`))
		}
	}))
	defer srv.Close()

	// A trailing slash on the endpoint is tolerated.
	c := New(srv.URL+"/", "k", "test")
	ctx := context.Background()

	var one map[string]any
	if err := c.Get(ctx, "project.one", map[string]string{"projectId": "p 1"}, &one); err != nil || one["name"] != "demo" {
		t.Fatalf("Get: %v %v", one, err)
	}
	var created map[string]any
	if err := c.Post(ctx, "project.create", map[string]any{"name": "demo"}, &created); err != nil {
		t.Fatalf("Post: %v", err)
	}
	if err := c.Post(ctx, "project.remove", map[string]any{"projectId": "p1"}, &created); err != nil {
		t.Fatalf("Post with empty response: %v", err)
	}

	err := c.Get(ctx, "nope.one", nil, nil)
	if !IsNotFound(err) {
		t.Fatalf("want not-found, got %v", err)
	}
	if IsNotFound(nil) {
		t.Fatal("nil is not a not-found error")
	}
}

func TestTrigger(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/slow.deploy":
			select {
			case <-release:
			case <-r.Context().Done():
			}
		case "/api/bad.deploy":
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	defer close(release)

	c := New(srv.URL, "k", "test")
	c.DeployWait = 50 * time.Millisecond
	ctx := context.Background()

	if timedOut, err := c.Trigger(ctx, "fast.deploy", nil); timedOut || err != nil {
		t.Fatalf("fast deploy: timedOut=%v err=%v", timedOut, err)
	}
	// Our own wait elapsing means "accepted, still running" — not a failure.
	if timedOut, err := c.Trigger(ctx, "slow.deploy", nil); !timedOut || err != nil {
		t.Fatalf("slow deploy: timedOut=%v err=%v", timedOut, err)
	}
	if _, err := c.Trigger(ctx, "bad.deploy", nil); err == nil {
		t.Fatal("HTTP errors must surface")
	}
	// The caller cancelling is a real error, not a deploy timeout.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if timedOut, err := c.Trigger(cctx, "slow.deploy", nil); timedOut || err == nil {
		t.Fatalf("cancelled: timedOut=%v err=%v", timedOut, err)
	}
}
