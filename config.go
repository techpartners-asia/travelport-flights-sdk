package sdk

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
)

// Pre-production endpoints, the defaults. Bookings there are not real.
const (
	PreProductionBaseURL = "https://api.pp.travelport.net"
	PreProductionAuthURL = "https://auth.pp.travelport.net/oauth/token"
)

// apiVersion is the Flights API version this SDK is built against.
const apiVersion = "11"

// Config holds what New needs. The credentials are required; the rest default.
//
//	client, err := sdk.New(sdk.Config{
//	    Username:     os.Getenv("TRAVELPORT_USERNAME"),
//	    Password:     os.Getenv("TRAVELPORT_PASSWORD"),
//	    ClientID:     os.Getenv("TRAVELPORT_CLIENT_ID"),
//	    ClientSecret: os.Getenv("TRAVELPORT_CLIENT_SECRET"),
//	    AccessGroup:  os.Getenv("TRAVELPORT_ACCESS_GROUP"),
//	})
type Config struct {
	// Username and Password are the TripServices user (OAuth password grant).
	Username, Password string
	// ClientID and ClientSecret identify the application.
	ClientID, ClientSecret string
	// AccessGroup is sent as XAUTH_TRAVELPORT_ACCESSGROUP and selects the
	// agency's pseudo city configuration.
	AccessGroup string
	// BaseURL and AuthURL are the API root and OAuth token endpoint. They
	// default to pre-production; set both to the production URLs from your
	// Travelport onboarding to go live, where bookings and tickets are real.
	BaseURL, AuthURL string

	// HTTPClient, when set, is used for every request; its own timeout applies.
	HTTPClient *http.Client
	// Timeout bounds each request when HTTPClient is nil. Defaults to 60s.
	Timeout time.Duration
	// Logger, when set, receives one Debug record per call: operation, path,
	// status, timing and sizes, plus Travelport's error messages. Bodies are
	// never logged, since they carry passport and contact data, and the token
	// exchange logs nothing.
	Logger *slog.Logger
	// SkipCredentialCheck stops New from fetching a token before returning.
	SkipCredentialCheck bool
}

func (c Config) urls() (base, auth string) {
	if c.BaseURL == "" {
		return PreProductionBaseURL, PreProductionAuthURL
	}
	return c.BaseURL, c.AuthURL
}

func (c Config) validate() error {
	var errs apierr.ValidationErrors
	for _, f := range []struct{ name, value string }{
		{"Username", c.Username}, {"Password", c.Password}, {"ClientID", c.ClientID},
		{"ClientSecret", c.ClientSecret}, {"AccessGroup", c.AccessGroup},
	} {
		if f.value == "" {
			errs = errs.Append(f.name, "is required")
		}
	}
	if (c.BaseURL == "") != (c.AuthURL == "") {
		errs = errs.Append("BaseURL", "and AuthURL must be set together")
	}
	if c.Timeout < 0 {
		errs = append(errs, apierr.Invalidf("Timeout", "must not be negative, got %s", c.Timeout))
	}
	return errs.OrNil()
}
