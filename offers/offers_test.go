package offers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelporttest"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/offers"
)

const (
	sydney    = "SYD"
	melbourne = "MEL"
	searchURL = "/catalogproductofferings"
	priceURL  = "/offers/buildfromproducts"
)

func roundTrip() offers.SearchQuery {
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	return offers.SearchQuery{
		Routes: []offers.Route{
			{From: sydney, To: melbourne, Date: day},
			{From: melbourne, To: sydney, Date: day.AddDate(0, 0, 7)},
		},
		Passengers: itinerary.Passengers{Adults: 1},
		Cabin:      itinerary.Economy,
	}
}

// The fixture is a trimmed DevKit round trip. Its outbound j1 pairs with two
// return options, and j2, j3 and j4 are 2x1 each: 12 journeys in all.
func TestSearchJoinsLegsIntoJourneys(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, searchURL, "testdata/search_roundtrip.json")

	found, err := offers.NewService(srv.Client()).Search(context.Background(), roundTrip())
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 12 {
		t.Fatalf("offers = %d, want 12", len(found))
	}
	o := found[0]
	if o.Price.Total.String() != "524.94 AUD" || o.Refund != offers.NonRefundable {
		t.Errorf("price/refund = %s %v", o.Price.Total, o.Refund)
	}
	if len(o.Legs) != 2 || o.Legs[0].Origin() != sydney || o.Legs[0].Destination() != melbourne || o.Legs[1].Origin() != melbourne {
		t.Fatalf("legs = %+v", o.Legs)
	}
	seg := o.Legs[0].Segments[0]
	if seg.Carrier != "QF" || seg.BookingClass != "O" || seg.FareBasis != "ODQW" || seg.Cabin != itinerary.Economy ||
		seg.BrandTier != 1 || seg.Departure.IsZero() || seg.Duration == 0 {
		t.Errorf("segment = %+v", seg)
	}
	pp := o.Price.PerPassenger
	if len(pp) != 1 || pp[0].Type != itinerary.Adult || pp[0].Taxes.Decimal() != "156.40" {
		t.Errorf("per passenger = %+v", pp)
	}
	if o.ID == "" || o.ID == found[1].ID {
		t.Errorf("IDs not distinct: %q %q", o.ID, found[1].ID)
	}

	var sent struct {
		Request struct {
			PassengerCriteria []struct{ Number int }
			Modifiers         struct{ SearchRepresentation string } `json:"CustomResponseModifiersAir"`
			Search            []struct{ DepartureDate string }      `json:"SearchCriteriaFlight"`
		} `json:"CatalogProductOfferingsRequest"`
	}
	if err := json.Unmarshal([]byte(srv.Calls()[0].Body), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Request.Modifiers.SearchRepresentation != "Journey" || len(sent.Request.Search) != 2 ||
		sent.Request.Search[1].DepartureDate != "2026-12-27" || sent.Request.PassengerCriteria[0].Number != 1 {
		t.Errorf("request = %+v", sent.Request)
	}
}

func TestSearchCapsOffers(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, searchURL, "testdata/search_roundtrip.json")
	q := roundTrip()
	q.MaxOffers = 3
	found, err := offers.NewService(srv.Client()).Search(context.Background(), q)
	if err != nil || len(found) != 3 {
		t.Fatalf("offers = %d, %v; want 3", len(found), err)
	}
}

func TestSearchRejectsBadQueryWithoutCalling(t *testing.T) {
	srv := travelporttest.New(t)
	q := roundTrip()
	q.Routes[0].From = "sydney"
	q.Passengers = itinerary.Passengers{Adults: 1, Infants: 2}
	_, err := offers.NewService(srv.Client()).Search(context.Background(), q)
	if !errors.Is(err, apierr.ErrValidation) || !strings.Contains(err.Error(), "Infants") {
		t.Fatalf("err = %v, want a validation error naming Infants", err)
	}
	if len(srv.Calls()) != 0 {
		t.Error("a rejected query reached Travelport")
	}
}

func oneWay() offers.Offer {
	dep := time.Date(2026, 1, 2, 8, 20, 0, 0, time.UTC)
	return offers.Offer{Itinerary: itinerary.Itinerary{
		Passengers: itinerary.Passengers{Adults: 1},
		Legs: []itinerary.Leg{{Segments: []itinerary.Segment{{
			Carrier: "AA", FlightNumber: "2833", From: "ORD", To: "DEN",
			Departure: dep, Arrival: dep.Add(2 * time.Hour), BookingClass: "Y", Cabin: itinerary.Economy,
		}}}},
	}}
}

func TestPriceReadsRulesAndBaggage(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, priceURL, "testdata/price.json")

	p, err := offers.NewService(srv.Client()).Price(context.Background(), oneWay())
	if err != nil {
		t.Fatal(err)
	}
	if p.Price.Total.String() != "872.80 AUD" || p.Price.Base.Decimal() != "790.00" || p.ValidatingCarrier != "AA" {
		t.Errorf("price = %s base %s vc %q", p.Price.Total, p.Price.Base, p.ValidatingCarrier)
	}
	if got := p.RefundFor(itinerary.Adult); got != offers.NonRefundable {
		t.Errorf("refund = %v, want non-refundable (100%% cancel penalty)", got)
	}
	change := p.Penalties[0].Change[0]
	if !change.Permitted || change.Amount == nil || change.Amount.String() != "0.00 AUD" {
		t.Errorf("change = %+v", change)
	}
	if p.Baggage[0].Kind != "FirstCheckedBag" || p.Baggage[0].Allowance != "0P" || p.PaymentTimeLimit.IsZero() {
		t.Errorf("baggage = %+v, limit %v", p.Baggage[0], p.PaymentTimeLimit)
	}
	if fb := p.Legs[0].Segments[0].FareBasis; fb == "" {
		t.Error("priced segment lost its fare basis")
	}

	var sent struct {
		Validate bool `json:"validateInventoryInd"`
		Build    struct {
			Products []struct {
				Flights []struct {
					Carrier, DepartureDate, DepartureTime, ClassOfService string
				} `json:"SpecificFlightCriteria"`
			} `json:"ProductCriteriaAir"`
		} `json:"BuildFromProductsRequest"`
	}
	if err := json.Unmarshal([]byte(srv.Calls()[0].Body), &sent); err != nil {
		t.Fatal(err)
	}
	f := sent.Build.Products[0].Flights[0]
	if !sent.Validate || f.Carrier != "AA" || f.DepartureDate != "2026-01-02" || f.DepartureTime != "08:20:00" || f.ClassOfService != "Y" {
		t.Errorf("price request = %+v", sent)
	}
}

func TestPriceFareGoneIsRejected(t *testing.T) {
	srv := travelporttest.New(t)
	srv.Handle(http.MethodPost, priceURL, travelporttest.Reply{Status: http.StatusOK,
		Body: `{"OfferListResponse":{"Result":{"Error":[{"StatusCode":400,"Message":"NO FARE FOR BOOKING CODE"}]}}}`})

	_, err := offers.NewService(srv.Client()).Price(context.Background(), oneWay())
	var apiErr *apierr.APIError
	if !errors.Is(err, apierr.ErrRejected) || !errors.As(err, &apiErr) || !apiErr.Contains("no fare for booking code") {
		t.Fatalf("err = %v, want rejected with the Travelport message", err)
	}
}

func TestServerErrorIsTyped(t *testing.T) {
	srv := travelporttest.New(t)
	srv.Handle(http.MethodPost, searchURL, travelporttest.Reply{Status: http.StatusBadGateway, Body: "<html>bad gateway</html>"})
	_, err := offers.NewService(srv.Client()).Search(context.Background(), roundTrip())
	if !errors.Is(err, apierr.ErrServer) || !strings.Contains(err.Error(), "bad gateway") {
		t.Fatalf("err = %v, want ErrServer with the body", err)
	}
}

// sentPassengers are the criteria of a search or price request as
// "type x number @ age".
func sentPassengers(t *testing.T, body string) string {
	t.Helper()
	type criteria []struct {
		Number, Age       int
		PassengerTypeCode string
	}
	var sent struct {
		Search struct{ PassengerCriteria criteria } `json:"CatalogProductOfferingsRequest"`
		Price  struct{ PassengerCriteria criteria } `json:"BuildFromProductsRequest"`
	}
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range append(sent.Search.PassengerCriteria, sent.Price.PassengerCriteria...) {
		out = append(out, fmt.Sprintf("%sx%d@%d", p.PassengerTypeCode, p.Number, p.Age))
	}
	return strings.Join(out, " ")
}

func TestChildrenAreSentWithAnAge(t *testing.T) {
	for _, tc := range []struct {
		name string
		ages []int
		want string
	}{
		{"ages unknown", nil, "ADTx2@0 CNNx3@8 INFx1@0"},
		{"one criteria per age", []int{10, 4, 10}, "ADTx2@0 CNNx1@4 CNNx2@10 INFx1@0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := travelporttest.New(t)
			srv.HandleFile(http.MethodPost, searchURL, "testdata/search_roundtrip.json")
			srv.HandleFile(http.MethodPost, priceURL, "testdata/price.json")
			svc := offers.NewService(srv.Client())
			q := roundTrip()
			q.Passengers, q.ChildAges = itinerary.Passengers{Adults: 2, Children: 3, Infants: 1}, tc.ages
			found, err := svc.Search(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Price(context.Background(), found[0]); err != nil {
				t.Fatal(err)
			}
			for i, c := range srv.Calls() {
				if got := sentPassengers(t, c.Body); got != tc.want {
					t.Errorf("call %d sent %s, want %s", i, got, tc.want)
				}
			}
		})
	}
}

func TestSearchRejectsBadChildAges(t *testing.T) {
	srv := travelporttest.New(t)
	for _, ages := range [][]int{{8}, {8, 0}, {8, 18}} {
		q := roundTrip()
		q.Passengers, q.ChildAges = itinerary.Passengers{Adults: 1, Children: 2}, ages
		_, err := offers.NewService(srv.Client()).Search(context.Background(), q)
		if !errors.Is(err, apierr.ErrValidation) || !strings.Contains(err.Error(), "ChildAges") {
			t.Errorf("ages %v: err = %v, want a ChildAges validation error", ages, err)
		}
	}
	if len(srv.Calls()) != 0 {
		t.Error("a rejected query reached Travelport")
	}
}

func TestRefundForIgnoresRulesAfterDeparture(t *testing.T) {
	whole := func(when ...string) offers.Penalty { return offers.Penalty{Permitted: true, Percent: 100, When: when} }
	fee := offers.Penalty{Permitted: true, Percent: 20, When: []string{"BeforeDeparture"}}
	for _, tc := range []struct {
		name   string
		cancel []offers.Penalty
		want   offers.Refundability
	}{
		{"fee before, whole fare after", []offers.Penalty{fee, whole("AfterDeparture"), whole("NoShow")}, offers.Refundable},
		{"nothing stated for before", []offers.Penalty{whole("AfterDeparture")}, offers.RefundUnknown},
		{"whole fare anytime", []offers.Penalty{fee, whole("Anytime")}, offers.NonRefundable},
		{"whole fare before and after", []offers.Penalty{whole("AfterDeparture", "BeforeDeparture")}, offers.NonRefundable},
		{"no timing means always", []offers.Penalty{whole()}, offers.NonRefundable},
	} {
		p := offers.PricedOffer{Penalties: []offers.Penalties{{Cancel: tc.cancel}}}
		if got := p.RefundFor(itinerary.Adult); got != tc.want {
			t.Errorf("%s: refund = %v, want %v", tc.name, got, tc.want)
		}
	}
}
