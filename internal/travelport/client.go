// Package travelport is the SDK's transport: it authenticates, sends requests
// and turns replies into either a decoded wire struct or a typed error.
//
// It lives under internal/ with the wire DTOs, which is what enforces the
// anti-corruption layer: callers cannot import it, so they cannot come to
// depend on Travelport's JSON shapes.
package travelport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
)

const (
	headerContentType = "Content-Type"
	mimeJSON          = "application/json"

	// defaultTimeout applies when the caller supplies neither a timeout nor an
	// http.Client. Wide multi-city searches are slow, so it is generous.
	defaultTimeout = 60 * time.Second
	// maxResponseBytes bounds memory if a proxy returns something unexpected.
	// A large round-trip search runs to a few megabytes.
	maxResponseBytes = 64 << 20
	// maxBodySnippet is how much of an unreadable error body APIError keeps.
	maxBodySnippet = 300

	logMessage = "travelport exchange"
)

// Options configures a Client. It duplicates part of sdk.Config because the
// root package imports this one and the dependency cannot run both ways.
type Options struct {
	Username, Password, ClientID, ClientSecret string
	// AccessGroup is sent as XAUTH_TRAVELPORT_ACCESSGROUP on every call;
	// when empty, PCC ("{PCC}_{GDS}") is sent as TVP-PCC-CORE instead.
	AccessGroup, PCC string
	// BaseURL is the API root without the version, e.g. https://api.pp.travelport.net.
	BaseURL string
	// AuthURL is the OAuth token endpoint.
	AuthURL string
	// Version is the API version path segment and default Content-Version.
	Version    string
	HTTPClient *http.Client
	Timeout    time.Duration
	Logger     *slog.Logger
}

// Client sends authenticated requests to Travelport. Safe for concurrent use.
type Client struct {
	base        string
	version     string
	accessGroup string
	pcc         string
	http        *http.Client
	tokens      *tokenManager
	logger      *slog.Logger
}

// NewClient returns a Client for opts. It does not contact Travelport; call
// Ping to verify the credentials eagerly.
func NewClient(opts Options) *Client {
	httpClient := opts.HTTPClient
	if httpClient == nil {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = defaultTimeout
		}
		httpClient = &http.Client{Timeout: timeout}
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Client{
		base:        strings.TrimRight(opts.BaseURL, "/"),
		version:     opts.Version,
		accessGroup: opts.AccessGroup,
		pcc:         opts.PCC,
		http:        httpClient,
		logger:      logger,
		tokens: &tokenManager{
			url:      opts.AuthURL,
			username: opts.Username,
			password: opts.Password,
			id:       opts.ClientID,
			secret:   opts.ClientSecret,
			http:     httpClient,
		},
	}
}

// Ping verifies the credentials by obtaining a token.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.tokens.token(ctx)
	return err
}

// Request describes one call.
type Request struct {
	// Op names the call in logs, e.g. "search".
	Op string
	// Method is the HTTP method. Empty means POST, the common case here.
	Method string
	// Path is the path after the version, e.g. "/air/catalog/search/catalogproductofferings".
	Path  string
	Query url.Values
	// Body, when non-nil, is JSON-encoded.
	Body any
}

// Do sends req and decodes a 2xx reply into T. Any other status becomes an
// *apierr.APIError. A 401 retries once with a fresh token.
//
// It is a function because Go has no type parameters on methods.
func Do[T any](ctx context.Context, c *Client, req Request) (*T, error) {
	body, err := c.exchange(ctx, req)
	if isUnauthorized(err) {
		c.tokens.forget()
		body, err = c.exchange(ctx, req)
	}
	if err != nil {
		return nil, err
	}
	out := new(T)
	if len(body) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return nil, fmt.Errorf("travelport: decode %s reply: %w", req.Op, err)
	}
	return out, nil
}

func isUnauthorized(err error) bool {
	var apiErr *apierr.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized
}

func (c *Client) exchange(ctx context.Context, r Request) ([]byte, error) {
	token, err := c.tokens.token(ctx)
	if err != nil {
		return nil, err
	}
	req, reqBytes, err := c.build(ctx, r, token)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	status, body, err := send(c.http, req)
	attrs := []any{
		slog.String("op", r.Op),
		slog.String("method", req.Method),
		slog.String("path", r.Path),
		slog.Int("http_status", status),
		slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		slog.Int("req_bytes", reqBytes),
		slog.Int("resp_bytes", len(body)),
	}
	if err != nil {
		c.logger.DebugContext(ctx, logMessage, append(attrs, slog.String("error", err.Error()))...)
		return nil, fmt.Errorf("travelport: %s: %w", r.Op, err)
	}
	// Bodies are not logged: requests carry passport and contact data, and a
	// search reply runs to megabytes. The Travelport messages say what failed.
	if status < 200 || status > 299 {
		apiErr := newAPIError(status, body)
		c.logger.DebugContext(ctx, logMessage, append(attrs, slog.String("error", apiErr.Error()))...)
		return nil, apiErr
	}
	c.logger.DebugContext(ctx, logMessage, attrs...)
	return body, nil
}

func (c *Client) build(ctx context.Context, r Request, token string) (*http.Request, int, error) {
	method := r.Method
	if method == "" {
		method = http.MethodPost
	}
	var reader io.Reader
	size := 0
	if r.Body != nil {
		raw, err := json.Marshal(r.Body)
		if err != nil {
			return nil, 0, fmt.Errorf("travelport: encode %s request: %w", r.Op, err)
		}
		reader, size = bytes.NewReader(raw), len(raw)
	}
	endpoint := c.base + "/" + c.version + r.Path
	if len(r.Query) > 0 {
		endpoint += "?" + r.Query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, 0, fmt.Errorf("travelport: build %s request: %w", r.Op, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", mimeJSON)
	req.Header.Set(headerContentType, mimeJSON)
	if c.accessGroup != "" {
		req.Header.Set("XAUTH_TRAVELPORT_ACCESSGROUP", c.accessGroup)
	} else {
		req.Header.Set("TVP-PCC-CORE", c.pcc)
	}
	req.Header.Set("Content-Version", c.version)
	req.Header.Set("Accept-Version", c.version)
	return req, size, nil
}

func send(hc *http.Client, req *http.Request) (int, []byte, error) {
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	return resp.StatusCode, body, err
}

// Result is Travelport's in-band status block, present in most replies.
type Result struct {
	Error []struct {
		StatusCode int    `json:"StatusCode"`
		Message    string `json:"Message"`
	} `json:"Error"`
}

// envelope is the shape every reply shares: one top-level key naming the
// response type, holding a transaction id and an optional Result.
type envelope struct {
	TransactionID string  `json:"transactionId"`
	Result        *Result `json:"Result"`
}

// peek finds the Result of any reply without knowing its top-level key.
func peek(body []byte) envelope {
	var top map[string]json.RawMessage
	if json.Unmarshal(body, &top) != nil {
		return envelope{}
	}
	for _, v := range top {
		var e envelope
		if json.Unmarshal(v, &e) == nil && e.Result != nil {
			return e
		}
	}
	return envelope{}
}

func newAPIError(status int, body []byte) *apierr.APIError {
	e := peek(body)
	out := &apierr.APIError{StatusCode: status, TransactionID: e.TransactionID}
	if e.Result != nil {
		for _, d := range e.Result.Error {
			out.Details = append(out.Details, apierr.Detail{Code: d.StatusCode, Message: d.Message})
		}
	}
	if len(out.Details) == 0 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > maxBodySnippet {
			snippet = snippet[:maxBodySnippet] + "..."
		}
		out.Body = snippet
	}
	return out
}

// Rejected turns a 2xx reply that came back without the expected result into
// an *apierr.APIError carrying whatever errors the reply reported. Call it
// when the payload a service needs is missing.
func Rejected(body any, what string) error {
	raw, _ := json.Marshal(body)
	e := newAPIError(http.StatusOK, raw)
	if len(e.Details) == 0 {
		e.Body = what
	}
	return e
}
