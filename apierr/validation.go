package apierr

import (
	"errors"
	"fmt"
	"strings"
)

// ErrValidation marks a request the SDK rejected before sending it.
var ErrValidation = errors.New("validation failed")

// ValidationError names one field the SDK found wrong before any network call.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string { return e.Field + " " + e.Reason }

// Unwrap lets errors.Is(err, ErrValidation) match.
func (e *ValidationError) Unwrap() error { return ErrValidation }

// Invalidf builds a ValidationError with a formatted reason.
func Invalidf(field, format string, args ...any) *ValidationError {
	return &ValidationError{Field: field, Reason: fmt.Sprintf(format, args...)}
}

// ValidationErrors reports every problem with a request at once, so a caller
// fixes them in one pass.
type ValidationErrors []*ValidationError

func (e ValidationErrors) Error() string {
	parts := make([]string, 0, len(e))
	for _, v := range e {
		parts = append(parts, v.Error())
	}
	return "invalid request: " + strings.Join(parts, "; ")
}

// Unwrap lets errors.Is and errors.As see each failure.
func (e ValidationErrors) Unwrap() []error {
	out := make([]error, 0, len(e))
	for _, v := range e {
		out = append(out, v)
	}
	return out
}

// Append adds a failure.
func (e ValidationErrors) Append(field, reason string) ValidationErrors {
	return append(e, &ValidationError{Field: field, Reason: reason})
}

// OrNil returns nil when there are no failures, so a nil ValidationErrors does
// not become a non-nil error interface.
func (e ValidationErrors) OrNil() error {
	if len(e) == 0 {
		return nil
	}
	return e
}
