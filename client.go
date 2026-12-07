// Package flights is a Go client for the Travelport TripServices Flights (Air) JSON API v11,
// built from the "V11 GDS Air Full Payload" DevKit (v26.11.1).
//
// Request bodies are passed as any JSON-marshalable value and responses come back as
// json.RawMessage; see the DevKit Postman collection / OpenAPI schema for payload shapes.
package flights

//go:generate python3 -I tools/gentypes.py openapi/air-v11.37.3.json types_gen.go
//go:generate gofmt -w types_gen.go

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Pre-production endpoints used by the DevKit.
const (
	PreProdBaseURL = "https://api.pp.travelport.net"
	PreProdAuthURL = "https://auth.pp.travelport.net/oauth/token"
	DefaultVersion = "11"
)

const headerContentType = "Content-Type"

// Config holds TripServices credentials. All fields except URLs/Version/HTTPClient are required.
type Config struct {
	Username     string
	Password     string
	ClientID     string
	ClientSecret string
	AccessGroup  string // XAUTH_TRAVELPORT_ACCESSGROUP

	BaseURL    string // default PreProdBaseURL
	AuthURL    string // default PreProdAuthURL
	Version    string // default "11"
	HTTPClient *http.Client
}

// Client calls the Flights API. Safe for concurrent use.
type Client struct {
	cfg Config
	hc  *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

// APIError is returned for any non-2xx response.
type APIError struct {
	StatusCode int
	Body       []byte
}

func (e *APIError) Error() string {
	return fmt.Sprintf("travelport: HTTP %d: %s", e.StatusCode, e.Body)
}

// Option tweaks a single request, e.g. to set Content-Version or extra headers.
type Option func(*http.Request)

// WithHeader sets a request header (e.g. "Content-Version", "taxBreakDown", "TraceId").
func WithHeader(key, value string) Option {
	return func(r *http.Request) { r.Header.Set(key, value) }
}

// WithQuery adds a query parameter.
func WithQuery(key, value string) Option {
	return func(r *http.Request) {
		q := r.URL.Query()
		q.Add(key, value)
		r.URL.RawQuery = q.Encode()
	}
}

// New validates cfg and returns a Client.
func New(cfg Config) (*Client, error) {
	if cfg.Username == "" || cfg.Password == "" || cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.AccessGroup == "" {
		return nil, fmt.Errorf("travelport: Username, Password, ClientID, ClientSecret and AccessGroup are required")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = PreProdBaseURL
	}
	if cfg.AuthURL == "" {
		cfg.AuthURL = PreProdAuthURL
	}
	if cfg.Version == "" {
		cfg.Version = DefaultVersion
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &Client{cfg: cfg, hc: hc}, nil
}

// Token returns a cached OAuth access token, fetching a new one when it is within 60s of expiry.
func (c *Client) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	form := url.Values{
		"grant_type":    {"password"},
		"username":      {c.cfg.Username},
		"password":      {c.cfg.Password},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.AuthURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set(headerContentType, "application/x-www-form-urlencoded")
	body, err := c.send(req)
	if err != nil {
		return "", err
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return "", fmt.Errorf("travelport: bad token response: %w", err)
	}
	c.token = tok.AccessToken
	c.expires = time.Now().Add(time.Duration(tok.ExpiresIn)*time.Second - time.Minute)
	return c.token, nil
}

// Do sends an authenticated request to {BaseURL}/{Version}{path}. body may be nil.
// Use it for any endpoint not wrapped by a typed method.
func (c *Client) Do(ctx context.Context, method, path string, body any, opts ...Option) (json.RawMessage, error) {
	token, err := c.Token(ctx)
	if err != nil {
		return nil, err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+"/"+c.cfg.Version+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set(headerContentType, "application/json")
	req.Header.Set("XAUTH_TRAVELPORT_ACCESSGROUP", c.cfg.AccessGroup)
	req.Header.Set("Content-Version", c.cfg.Version)
	req.Header.Set("Accept-Version", c.cfg.Version)
	for _, o := range opts {
		o(req)
	}
	return c.send(req)
}

func (c *Client) send(req *http.Request) (json.RawMessage, error) {
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &APIError{StatusCode: resp.StatusCode, Body: b}
	}
	return b, nil
}
