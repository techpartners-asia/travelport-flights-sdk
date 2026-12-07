package travelport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// tokenSkew refreshes a token this long before Travelport says it expires, so
// a request never leaves with a token that dies in flight.
const tokenSkew = time.Minute

// tokenManager fetches and caches the OAuth password-grant token. It is a
// field of Client, not a global, so clients with different credentials coexist.
type tokenManager struct {
	url      string
	username string
	password string
	id       string
	secret   string
	http     *http.Client

	mu      sync.Mutex
	value   string
	expires time.Time
}

// token returns a cached token, or fetches one. The form carries the password
// and client secret, so neither it nor the reply is ever logged.
func (m *tokenManager) token(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.value != "" && time.Now().Before(m.expires) {
		return m.value, nil
	}
	form := url.Values{
		"grant_type":    {"password"},
		"username":      {m.username},
		"password":      {m.password},
		"client_id":     {m.id},
		"client_secret": {m.secret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("travelport: token request: %w", err)
	}
	req.Header.Set(headerContentType, "application/x-www-form-urlencoded")
	status, body, err := send(m.http, req)
	if err != nil {
		return "", fmt.Errorf("travelport: token: %w", err)
	}
	if status < 200 || status > 299 {
		return "", newAPIError(status, body)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return "", fmt.Errorf("travelport: token: unreadable reply (HTTP %d)", status)
	}
	m.value = tok.AccessToken
	m.expires = time.Now().Add(time.Duration(tok.ExpiresIn)*time.Second - tokenSkew)
	return m.value, nil
}

// forget drops the cached token, so the next call fetches a fresh one.
func (m *tokenManager) forget() {
	m.mu.Lock()
	m.value = ""
	m.mu.Unlock()
}
