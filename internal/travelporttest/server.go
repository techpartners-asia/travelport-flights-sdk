// Package travelporttest serves canned Travelport replies, so every context
// can be tested end to end without a network or credentials.
package travelporttest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport"
)

// Call is one request the server received.
type Call struct {
	Method string
	Path   string
	Query  url.Values
	Body   string
	Header http.Header
}

// Reply is what a route answers.
type Reply struct {
	Status int
	Body   string
}

// Server is a fake Travelport. Routes are keyed "METHOD /path-suffix"; the
// first whose suffix matches the request path answers.
type Server struct {
	*httptest.Server
	t *testing.T

	mu     sync.Mutex
	routes []route
	calls  []Call
}

type route struct {
	method, suffix string
	reply          Reply
}

// New starts a server that also answers the OAuth token endpoint.
func New(t *testing.T) *Server {
	t.Helper()
	s := &Server{t: t}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Handle answers method requests whose path ends in suffix with reply.
func (s *Server) Handle(method, suffix string, reply Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes = append(s.routes, route{method: method, suffix: suffix, reply: reply})
}

// HandleFile answers with 200 and the contents of a testdata file.
func (s *Server) HandleFile(method, suffix, path string) {
	s.t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	s.Handle(method, suffix, Reply{Status: http.StatusOK, Body: string(body)})
}

// Calls returns the requests received so far, token requests excluded.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/oauth/token" {
		_, _ = io.WriteString(w, `{"access_token":"test-token","expires_in":3600}`)
		return
	}
	s.mu.Lock()
	s.calls = append(s.calls, Call{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Body: string(body), Header: r.Header.Clone()})
	var reply *Reply
	for i := range s.routes {
		if s.routes[i].method == r.Method && strings.HasSuffix(r.URL.Path, s.routes[i].suffix) {
			reply = &s.routes[i].reply
			break
		}
	}
	s.mu.Unlock()
	if reply == nil {
		http.Error(w, `{"ErrorResponse":{"Result":{"Error":[{"StatusCode":404,"Message":"no fake route"}]}}}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(reply.Status)
	_, _ = io.WriteString(w, reply.Body)
}

// Client returns a transport client pointed at the server.
func (s *Server) Client() *travelport.Client {
	return travelport.NewClient(travelport.Options{
		Username: "u", Password: "p", ClientID: "id", ClientSecret: "secret", AccessGroup: "group",
		BaseURL: s.URL, AuthURL: s.URL + "/oauth/token", Version: "11",
		HTTPClient: s.Server.Client(),
	})
}
