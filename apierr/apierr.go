// Package apierr holds the error types every SDK call can return.
//
// It is a separate package because errors are part of the public API (callers
// match on them) while the wire DTOs that produce them are not. The root sdk
// package aliases these names, so callers normally write sdk.APIError and never
// import this package directly.
//
//	if errors.Is(err, apierr.ErrNotFound) { ... }
//
//	var apiErr *apierr.APIError
//	if errors.As(err, &apiErr) {
//	    for _, d := range apiErr.Details { fmt.Println(d.Code, d.Message) }
//	}
package apierr

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Sentinel errors for the failure kinds callers routinely branch on. Every
// APIError wraps at most one of these, so errors.Is works without inspecting
// the status code.
var (
	// ErrInvalidRequest is a 400: Travelport rejected the request as malformed.
	ErrInvalidRequest = errors.New("invalid request")
	// ErrUnauthorized is a 401: wrong credentials, or a token that could not be
	// refreshed.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrForbidden is a 403: valid credentials not entitled to this resource,
	// such as a wrong access group.
	ErrForbidden = errors.New("forbidden")
	// ErrNotFound is a 404: no such reservation, workbench or ticket.
	ErrNotFound = errors.New("not found")
	// ErrRateLimited is a 429.
	ErrRateLimited = errors.New("rate limited")
	// ErrServer is any 5xx, and is the class of failure worth retrying.
	ErrServer = errors.New("server error")
	// ErrRejected is a 2xx reply that carries Travelport errors and no result:
	// no availability, a fare that has gone, a sell that failed. Details says
	// which.
	ErrRejected = errors.New("rejected")
)

// Detail is one entry of Travelport's Result.Error list.
type Detail struct {
	// Code is Travelport's numeric status code for this error.
	Code int
	// Message explains it, e.g. "NO AVAILABILITY FOR THIS REQUEST".
	Message string
}

// APIError is returned when Travelport rejects a request, either with a
// non-2xx status or with a 2xx reply that carries only errors.
type APIError struct {
	// StatusCode is the HTTP status.
	StatusCode int
	// Details are the errors Travelport reported, in order. May be empty when
	// the reply was not Travelport JSON (a proxy error page, say).
	Details []Detail
	// TransactionID is Travelport's id for the exchange, for their support desk.
	TransactionID string
	// Body is the start of the raw response, kept for a reply with no Details.
	Body string
}

// Error renders the status and the first message.
func (e *APIError) Error() string {
	msg := e.Body
	if len(e.Details) > 0 {
		msgs := make([]string, 0, len(e.Details))
		for _, d := range e.Details {
			msgs = append(msgs, d.Message)
		}
		msg = strings.Join(msgs, "; ")
	}
	return fmt.Sprintf("travelport: HTTP %d: %s", e.StatusCode, msg)
}

// Unwrap returns the sentinel for the status, so errors.Is matches it.
func (e *APIError) Unwrap() error { return kindFor(e.StatusCode) }

// Contains reports whether any detail message contains text, ignoring case.
// Travelport has no stable error codes for "no availability" and similar, so
// matching on the message is the only option.
func (e *APIError) Contains(text string) bool {
	text = strings.ToUpper(text)
	for _, d := range e.Details {
		if strings.Contains(strings.ToUpper(d.Message), text) {
			return true
		}
	}
	return false
}

func kindFor(status int) error {
	switch {
	case status >= 200 && status < 300:
		return ErrRejected
	case status == http.StatusBadRequest:
		return ErrInvalidRequest
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status == http.StatusForbidden:
		return ErrForbidden
	case status == http.StatusNotFound:
		return ErrNotFound
	case status == http.StatusTooManyRequests:
		return ErrRateLimited
	case status >= 500:
		return ErrServer
	default:
		return nil
	}
}
