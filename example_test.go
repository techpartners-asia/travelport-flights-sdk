package sdk_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	sdk "github.com/techpartners-asia/travelport-flights-sdk"
	"github.com/techpartners-asia/travelport-flights-sdk/booking"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/offers"
)

// The whole flow: search, price, hold, ticket.
func Example() {
	client, err := sdk.New(sdk.Config{
		Username:     os.Getenv("TRAVELPORT_USERNAME"),
		Password:     os.Getenv("TRAVELPORT_PASSWORD"),
		ClientID:     os.Getenv("TRAVELPORT_CLIENT_ID"),
		ClientSecret: os.Getenv("TRAVELPORT_CLIENT_SECRET"),
		AccessGroup:  os.Getenv("TRAVELPORT_ACCESS_GROUP"),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	ctx := context.Background()
	found, err := client.Offers.Search(ctx, offers.SearchQuery{
		Routes:     []offers.Route{{From: "SYD", To: "MEL", Date: time.Now().AddDate(0, 1, 0)}},
		Passengers: itinerary.Passengers{Adults: 1},
	})
	if err != nil || len(found) == 0 {
		fmt.Println("nothing found", err)
		return
	}
	priced, err := client.Offers.Price(ctx, found[0])
	if errors.Is(err, sdk.ErrRejected) {
		fmt.Println("fare gone, search again")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	held, err := client.Booking.Hold(ctx, booking.HoldRequest{
		Offer: priced.Offer,
		Travelers: []booking.Traveler{{
			Type: itinerary.Adult, GivenName: "Bat", Surname: "Dorj", Gender: booking.Male,
			Email: "bat@example.com",
		}},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	ticketed, err := client.Booking.Issue(ctx, held.Locator)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(ticketed.Locator, ticketed.Tickets)
}
