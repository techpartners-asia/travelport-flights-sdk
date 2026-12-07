package sdk_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	sdk "github.com/techpartners-asia/travelport-flights-sdk"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelporttest"
)

func TestNewReportsEveryMissingField(t *testing.T) {
	_, err := sdk.New(sdk.Config{BaseURL: "https://example.test"})
	if !errors.Is(err, sdk.ErrValidation) {
		t.Fatalf("err = %v, want a validation error", err)
	}
	for _, field := range []string{"Username", "Password", "ClientID", "ClientSecret", "AccessGroup", "AuthURL"} {
		if !strings.Contains(err.Error(), field) {
			t.Errorf("error %q does not name %s", err, field)
		}
	}
}

func TestPCCIsSentWhenNoAccessGroup(t *testing.T) {
	srv := travelporttest.New(t)
	c, err := sdk.New(sdk.Config{
		Username: "u", Password: "p", ClientID: "id", ClientSecret: "secret", PCC: "79JP_1G",
		BaseURL: srv.URL, AuthURL: srv.URL + "/oauth/token", HTTPClient: srv.Server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Booking.Get(context.Background(), "ABC123") // the fake 404s; only the headers matter
	calls := srv.Calls()
	if len(calls) == 0 {
		t.Fatal("no call reached the server")
	}
	h := calls[0].Header
	if h.Get("TVP-PCC-CORE") != "79JP_1G" || h.Get("XAUTH_TRAVELPORT_ACCESSGROUP") != "" {
		t.Errorf("headers = %v, want TVP-PCC-CORE only", h)
	}
}

func TestPCCNeedsGDSSuffix(t *testing.T) {
	_, err := sdk.New(sdk.Config{Username: "u", Password: "p", ClientID: "id", ClientSecret: "s", PCC: "79JP"})
	if !errors.Is(err, sdk.ErrValidation) || !strings.Contains(err.Error(), "PCC") {
		t.Fatalf("err = %v, want a PCC validation error", err)
	}
}
