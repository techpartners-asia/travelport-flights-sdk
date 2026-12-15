//go:build live

// Package livetest runs the SDK against Travelport pre-production. It reads
// credentials from the environment only and skips without them:
//
//	TRAVELPORT_USERNAME, TRAVELPORT_PASSWORD, TRAVELPORT_CLIENT_ID,
//	TRAVELPORT_CLIENT_SECRET, and TRAVELPORT_ACCESS_GROUP or TRAVELPORT_PCC
//	("{PCC}_{GDS}", e.g. 79JP_1G)
//
//	go test -tags live -v ./livetest
//
// Set TRAVELPORT_LIVE_BOOK=1 to also hold and then cancel a booking.
package livetest

import (
	"context"
	"os"
	"testing"
	"time"

	sdk "github.com/techpartners-asia/travelport-flights-sdk"
	"github.com/techpartners-asia/travelport-flights-sdk/booking"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/offers"
)

func client(t *testing.T) *sdk.Client {
	t.Helper()
	cfg := sdk.Config{
		Username:     os.Getenv("TRAVELPORT_USERNAME"),
		Password:     os.Getenv("TRAVELPORT_PASSWORD"),
		ClientID:     os.Getenv("TRAVELPORT_CLIENT_ID"),
		ClientSecret: os.Getenv("TRAVELPORT_CLIENT_SECRET"),
		AccessGroup:  os.Getenv("TRAVELPORT_ACCESS_GROUP"),
		PCC:          os.Getenv("TRAVELPORT_PCC"),
	}
	if cfg.Username == "" || (cfg.AccessGroup == "" && cfg.PCC == "") {
		t.Skip("Travelport credentials not set")
	}
	c, err := sdk.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSearchPriceHoldCancel(t *testing.T) {
	c := client(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	day := time.Now().AddDate(0, 1, 0)
	found, err := c.Offers.Search(ctx, offers.SearchQuery{
		Routes:     []offers.Route{{From: "SYD", To: "MEL", Date: day}, {From: "MEL", To: "SYD", Date: day.AddDate(0, 0, 5)}},
		Passengers: itinerary.Passengers{Adults: 1},
		MaxOffers:  20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("no offers")
	}
	t.Logf("%d offers, first %s %s", len(found), found[0].ID, found[0].Price.Total)

	priced, err := c.Offers.Price(ctx, found[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("priced %s, validating %s, refund %v", priced.Price.Total, priced.ValidatingCarrier, priced.RefundFor(itinerary.Adult))

	if os.Getenv("TRAVELPORT_LIVE_BOOK") != "1" {
		return
	}
	held, err := c.Booking.Hold(ctx, booking.HoldRequest{Offer: priced.Offer, Travelers: []booking.Traveler{{
		Type: itinerary.Adult, GivenName: "Test", Surname: "Traveler", Gender: booking.Male,
		BirthDate: time.Date(1986, 11, 11, 0, 0, 0, 0, time.UTC), Email: "test@example.com",
		Phone: &booking.Phone{CountryCode: "976", Number: "99112233"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("held %s confirmed=%v", held.Locator, held.Confirmed())
	if _, err := c.Booking.Cancel(ctx, held.Locator); err != nil {
		t.Fatalf("cancel %s: %v", held.Locator, err)
	}
}
