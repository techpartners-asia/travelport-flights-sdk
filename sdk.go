// Package sdk is a Go client for the Travelport TripServices Flights API (v11,
// GDS): searching and pricing flights, holding and ticketing bookings.
//
// # Getting started
//
//	client, err := sdk.New(sdk.Config{ /* credentials */ })
//	found, err := client.Offers.Search(ctx, offers.SearchQuery{
//	    Routes:     []offers.Route{{From: "ULN", To: "ICN", Date: day}},
//	    Passengers: itinerary.Passengers{Adults: 1},
//	})
//	priced, err := client.Offers.Price(ctx, found[0])
//	held, err := client.Booking.Hold(ctx, booking.HoldRequest{Offer: priced.Offer, Travelers: travelers})
//	ticketed, err := client.Booking.Issue(ctx, held.Locator)
//
// # Structure
//
// Three bounded contexts, each a package with its own types:
//
//   - offers  - what a journey costs, and its fare rules.
//   - booking - turning an offer into a reservation, ticketing and cancelling it.
//   - tickets - reading and voiding issued e-tickets.
//
// They share itinerary (passengers, legs, segments) and money. Travelport's
// JSON shapes live under internal/, so callers cannot depend on them.
//
// # Errors
//
//	if errors.Is(err, sdk.ErrRejected) { ... } // e.g. the fare has gone
//
//	var apiErr *sdk.APIError
//	if errors.As(err, &apiErr) {
//	    for _, d := range apiErr.Details { log.Println(d.Code, d.Message) }
//	}
//
// Requests the SDK can tell are wrong fail before any network call, matching
// sdk.ErrValidation.
package sdk

import (
	"context"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
	"github.com/techpartners-asia/travelport-flights-sdk/booking"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport"
	"github.com/techpartners-asia/travelport-flights-sdk/offers"
	"github.com/techpartners-asia/travelport-flights-sdk/tickets"
)

// Client is the entry point. It holds one authenticated connection and a
// service per context. Safe for concurrent use; several may coexist.
type Client struct {
	// Offers searches and prices flights.
	Offers offers.Service
	// Booking holds, retrieves, tickets and cancels reservations. Against
	// Production it creates real bookings and sales.
	Booking booking.Service
	// Tickets reads and voids issued tickets.
	Tickets tickets.Service

	transport *travelport.Client
}

// New returns a Client for cfg. It fetches a token before returning, so bad
// credentials fail here; set Config.SkipCredentialCheck to defer that.
func New(cfg Config) (*Client, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	base, auth := cfg.urls()
	transport := travelport.NewClient(travelport.Options{
		Username:     cfg.Username,
		Password:     cfg.Password,
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		AccessGroup:  cfg.AccessGroup,
		PCC:          cfg.PCC,
		BaseURL:      base,
		AuthURL:      auth,
		Version:      apiVersion,
		HTTPClient:   cfg.HTTPClient,
		Timeout:      cfg.Timeout,
		Logger:       cfg.Logger,
	})
	if !cfg.SkipCredentialCheck {
		if err := transport.Ping(context.Background()); err != nil {
			return nil, err
		}
	}
	return &Client{
		Offers:    offers.NewService(transport),
		Booking:   booking.NewService(transport),
		Tickets:   tickets.NewService(transport),
		transport: transport,
	}, nil
}

// Ping verifies that the credentials still authenticate, for a health check.
func (c *Client) Ping(ctx context.Context) error { return c.transport.Ping(ctx) }

// Error types, re-exported so callers need import only this package.
type (
	// APIError is returned when Travelport rejects a request.
	APIError = apierr.APIError
	// ErrorDetail is one Travelport error message.
	ErrorDetail = apierr.Detail
	// ValidationError names a field the SDK rejected before sending.
	ValidationError = apierr.ValidationError
	// ValidationErrors is a set of them reported together.
	ValidationErrors = apierr.ValidationErrors
)

// Sentinels, matched with errors.Is.
var (
	ErrValidation     = apierr.ErrValidation
	ErrInvalidRequest = apierr.ErrInvalidRequest
	ErrUnauthorized   = apierr.ErrUnauthorized
	ErrForbidden      = apierr.ErrForbidden
	ErrNotFound       = apierr.ErrNotFound
	ErrRateLimited    = apierr.ErrRateLimited
	ErrServer         = apierr.ErrServer
	ErrRejected       = apierr.ErrRejected
)
