// Package client is a minimal client for the nomploy REST API.
//
// The API is the panel's tRPC router surface exposed over HTTP at
// `<endpoint>/api/<router>.<procedure>`: GET for queries (input flattened into
// query params), POST for mutations (input as a JSON body). Auth is the
// `x-api-key` header.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to one nomploy panel.
type Client struct {
	endpoint  string
	apiKey    string
	userAgent string
	http      *http.Client

	// DeployWait is how long Trigger waits for a long-running action.
	DeployWait time.Duration
}

// APIError is a non-2xx response from the panel.
type APIError struct {
	Method    string
	Procedure string
	Status    int
	Body      string
}

func (e *APIError) Error() string {
	body := e.Body
	if len(body) > 500 {
		body = body[:500]
	}
	return fmt.Sprintf("nomploy %s %s failed: %d %s — %s",
		e.Method, e.Procedure, e.Status, http.StatusText(e.Status), body)
}

// IsNotFound reports whether err is a 404 from the panel.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

// New builds a client. endpoint is the panel base URL (no trailing /api).
func New(endpoint, apiKey, version string) *Client {
	return &Client{
		endpoint:   strings.TrimRight(endpoint, "/"),
		apiKey:     apiKey,
		userAgent:  "terraform-provider-nomploy/" + version,
		http:       &http.Client{},
		DeployWait: 120 * time.Second,
	}
}

// Get calls a query procedure. out may be nil.
func (c *Client) Get(ctx context.Context, procedure string, query map[string]string, out any) error {
	u := c.endpoint + "/api/" + procedure
	if len(query) > 0 {
		q := url.Values{}
		for k, v := range query {
			q.Set(k, v)
		}
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	return c.do(req, procedure, out)
}

// Post calls a mutation procedure with a JSON body. out may be nil.
func (c *Client) Post(ctx context.Context, procedure string, body any, out any) error {
	req, err := c.postRequest(ctx, procedure, body)
	if err != nil {
		return err
	}
	return c.do(req, procedure, out)
}

// Trigger fires a long-running action (a deploy) and waits up to DeployWait.
//
// Some deploy endpoints — the databases' `<engine>.deploy` — run synchronously
// (pull the image, register the job, then return), so the request can stay open
// a while. Hitting our own timeout is reported as timedOut=true with no error:
// the deploy was accepted and is still running. HTTP errors are returned.
func (c *Client) Trigger(ctx context.Context, procedure string, body any) (timedOut bool, err error) {
	tctx, cancel := context.WithTimeout(ctx, c.DeployWait)
	defer cancel()
	req, err := c.postRequest(tctx, procedure, body)
	if err != nil {
		return false, err
	}
	err = c.do(req, procedure, nil)
	if err != nil && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return true, nil
	}
	return false, err
}

func (c *Client) postRequest(ctx context.Context, procedure string, body any) (*http.Request, error) {
	if body == nil {
		body = map[string]any{}
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return http.NewRequestWithContext(ctx, http.MethodPost,
		c.endpoint+"/api/"+procedure, bytes.NewReader(buf))
}

func (c *Client) do(req *http.Request, procedure string, out any) error {
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "application/json")
	req.Header.Set("user-agent", c.userAgent)

	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &APIError{
			Method:    req.Method,
			Procedure: procedure,
			Status:    res.StatusCode,
			Body:      string(raw),
		}
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("nomploy %s %s: decoding response: %w", req.Method, procedure, err)
	}
	return nil
}
