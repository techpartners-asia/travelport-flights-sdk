package sdk_test

import (
	"errors"
	"strings"
	"testing"

	sdk "github.com/techpartners-asia/travelport-flights-sdk"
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
