package booking_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
	"github.com/techpartners-asia/travelport-flights-sdk/booking"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelporttest"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/offers"
)

const (
	locator      = "DVZ11L"
	workbenchID  = "1902e4f4-7497-4730-b41e-764429322652"
	commitSuffix = "/reservations/"
	sessionPath  = "/reservationworkbench"
	fromLocator  = "/buildfromlocator"
	heldLocator  = "DVZ961"
	locatorWB    = "7041667d-0717-4e5f-a6ea-9bf6e6e59399"
)

func offer() offers.Offer {
	dep := time.Date(2026, 1, 2, 8, 5, 0, 0, time.UTC)
	return offers.Offer{Itinerary: itinerary.Itinerary{
		Passengers: itinerary.Passengers{Adults: 1},
		Legs: []itinerary.Leg{{Segments: []itinerary.Segment{{
			Carrier: "AA", FlightNumber: "2833", From: "ORD", To: "DEN",
			Departure: dep, Arrival: dep.Add(112 * time.Minute), BookingClass: "Y", Cabin: itinerary.Economy,
		}}}},
	}}
}

func traveler() booking.Traveler {
	return booking.Traveler{
		Type: itinerary.Adult, GivenName: "Test", Surname: "Traveler", Gender: booking.Male,
		BirthDate: time.Date(1986, 11, 11, 0, 0, 0, 0, time.UTC),
		Email:     "traveler@example.com",
		Phone:     &booking.Phone{CountryCode: "976", Number: "99112233"},
		Passport: &booking.Passport{Number: "A123123", IssuingCountry: "MN", Nationality: "MN",
			Expiry: time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
}

func holdServer(t *testing.T) *travelporttest.Server {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, sessionPath, "testdata/workbench.json")
	srv.HandleFile(http.MethodPost, "/travelers", "testdata/traveler.json")
	srv.HandleFile(http.MethodPost, "/offers/buildfromproducts", "testdata/add_offer.json")
	srv.HandleFile(http.MethodPost, commitSuffix+workbenchID, "testdata/commit_roundtrip.json")
	return srv
}

func TestHoldBuildsAndCommitsAWorkbench(t *testing.T) {
	srv := holdServer(t)
	req := booking.HoldRequest{Offer: offer(), Travelers: []booking.Traveler{traveler()}, TicketBy: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}

	r, err := booking.NewService(srv.Client()).Hold(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if r.Locator != heldLocator || len(r.AirlineLocators) != 1 || r.AirlineLocators[0].Carrier != "1A" {
		t.Errorf("locators = %q %+v", r.Locator, r.AirlineLocators)
	}
	if !r.Confirmed() || len(r.Statuses) != 3 || r.Statuses[0].Flight != "QF1551" || r.Statuses[0].Code != "HK" {
		t.Errorf("statuses = %+v", r.Statuses)
	}
	if len(r.Legs) != 2 || len(r.Legs[0].Segments) != 2 || r.Legs[1].Origin() == "" {
		t.Errorf("legs = %+v", r.Legs)
	}
	if r.Total.String() != "1880.38 AUD" || r.PaymentTimeLimit.IsZero() || r.Ticketed() || len(r.Travelers) != 2 {
		t.Errorf("total %s limit %v tickets %v travelers %d", r.Total, r.PaymentTimeLimit, r.Tickets, len(r.Travelers))
	}

	calls := srv.Calls()
	if len(calls) != 4 {
		t.Fatalf("calls = %d, want open, traveler, offer, commit", len(calls))
	}
	var sent struct {
		PassengerTypeCode string `json:"passengerTypeCode"`
		PersonName        struct{ Given, Surname string }
		TravelDocument    []struct {
			DocNumber string `json:"docNumber"`
			Gender    string
		}
	}
	if err := json.Unmarshal([]byte(calls[1].Body), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.PassengerTypeCode != "ADT" || sent.PersonName.Surname != "Traveler" || sent.TravelDocument[0].DocNumber != "A123123" || sent.TravelDocument[0].Gender != "Male" {
		t.Errorf("traveler request = %+v", sent)
	}
	if !strings.Contains(calls[3].Body, `"Date":"2026-12-01"`) {
		t.Errorf("commit body %s lacks the ticketing notification", calls[3].Body)
	}
	if calls[1].Header.Get("XAUTH_TRAVELPORT_ACCESSGROUP") != "group" || calls[1].Header.Get("Authorization") != "Bearer test-token" {
		t.Error("auth headers missing")
	}
}

// The child turns 9 the day after departure, so 8 is the age that counts, not
// the one the offer was searched with.
func TestHoldBooksChildrenAtTheirAgeOnDeparture(t *testing.T) {
	srv := holdServer(t)
	o := offer()
	o.Passengers.Children, o.ChildAges = 1, []int{5}
	child := traveler()
	child.Type, child.BirthDate = itinerary.Child, time.Date(2017, 1, 3, 0, 0, 0, 0, time.UTC)

	req := booking.HoldRequest{Offer: o, Travelers: []booking.Traveler{traveler(), child}}
	if _, err := booking.NewService(srv.Client()).Hold(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if body := srv.Calls()[3].Body; !strings.Contains(body, `"age":8,"passengerTypeCode":"CNN"`) {
		t.Errorf("offer request %s lacks the child's age", body)
	}
}

func TestHoldDiscardsTheWorkbenchOnFailure(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, sessionPath, "testdata/workbench.json")
	srv.HandleFile(http.MethodPost, "/travelers", "testdata/traveler.json")
	srv.Handle(http.MethodPost, "/offers/buildfromproducts", travelporttest.Reply{Status: http.StatusOK,
		Body: `{"OfferListResponse":{"Result":{"Error":[{"StatusCode":400,"Message":"SELL NOT CONFIRMED"}]}}}`})
	srv.Handle(http.MethodDelete, sessionPath+"/"+workbenchID, travelporttest.Reply{Status: http.StatusOK})

	_, err := booking.NewService(srv.Client()).Hold(context.Background(), booking.HoldRequest{Offer: offer(), Travelers: []booking.Traveler{traveler()}})
	if !errors.Is(err, apierr.ErrRejected) || !strings.Contains(err.Error(), "SELL NOT CONFIRMED") {
		t.Fatalf("err = %v, want the sell failure", err)
	}
	calls := srv.Calls()
	if last := calls[len(calls)-1]; last.Method != http.MethodDelete {
		t.Errorf("last call = %s %s, want the workbench discarded", last.Method, last.Path)
	}
}

func TestHoldValidatesTravelersAgainstTheOffer(t *testing.T) {
	srv := travelporttest.New(t)
	child := traveler()
	child.Type, child.BirthDate, child.Passport = itinerary.Child, time.Time{}, nil
	_, err := booking.NewService(srv.Client()).Hold(context.Background(), booking.HoldRequest{Offer: offer(), Travelers: []booking.Traveler{child}})
	if !errors.Is(err, apierr.ErrValidation) || !strings.Contains(err.Error(), "BirthDate") || !strings.Contains(err.Error(), "passenger counts") {
		t.Fatalf("err = %v, want birth date and count failures", err)
	}
	if len(srv.Calls()) != 0 {
		t.Error("an invalid hold reached Travelport")
	}
}

func TestIssuePaysEachOfferAndReadsTickets(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, fromLocator, "testdata/workbench_from_locator.json")
	srv.HandleFile(http.MethodPost, "/formofpayment", "testdata/form_of_payment.json")
	srv.HandleFile(http.MethodPost, "/payments", "testdata/payment.json")
	srv.HandleFile(http.MethodPost, commitSuffix+locatorWB, "testdata/commit_ticketed.json")

	r, err := booking.NewService(srv.Client()).Issue(context.Background(), locator)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Ticketed() || r.Tickets[0].Number != "0019905446534" || r.Tickets[0].Total.Decimal() != "872.80" {
		t.Errorf("tickets = %+v", r.Tickets)
	}
	calls := srv.Calls()
	if calls[0].Query.Get("Locator") != locator {
		t.Errorf("workbench query = %v", calls[0].Query)
	}
	var pay struct {
		Amount struct {
			Code  string  `json:"code"`
			Value float64 `json:"value"`
		}
		FormOfPaymentIdentifier struct{ Identifier struct{ Value string } }
		OfferIdentifier         []struct{ Identifier struct{ Value string } }
	}
	if err := json.Unmarshal([]byte(calls[2].Body), &pay); err != nil {
		t.Fatal(err)
	}
	if pay.Amount.Code != "AUD" || pay.Amount.Value != 872.8 || pay.FormOfPaymentIdentifier.Identifier.Value != locatorWB ||
		pay.OfferIdentifier[0].Identifier.Value != "a059d2f2-5d98-4e1b-885d-26b4d0896f64" {
		t.Errorf("payment = %+v", pay)
	}
}

func TestIssueRejectsCommitWithoutTicket(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, fromLocator, "testdata/workbench_from_locator.json")
	srv.HandleFile(http.MethodPost, "/formofpayment", "testdata/form_of_payment.json")
	srv.HandleFile(http.MethodPost, "/payments", "testdata/payment.json")
	srv.HandleFile(http.MethodPost, commitSuffix+locatorWB, "testdata/commit_not_ticketed.json")

	_, err := booking.NewService(srv.Client()).Issue(context.Background(), locator)
	var ae *apierr.APIError
	if !errors.Is(err, apierr.ErrRejected) || !errors.As(err, &ae) || !ae.Contains("INVALID ND LINKAGE") {
		t.Fatalf("err = %v", err)
	}
}

// A refused issue leaves its form of payment on the booking: the next one pays
// with it, because the host refuses to add it twice.
func TestIssueReusesTheFormOfPaymentOfARefusedIssue(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, fromLocator, "testdata/workbench_after_refused_issue.json")
	srv.HandleFile(http.MethodPost, "/payments", "testdata/payment.json")
	srv.HandleFile(http.MethodPost, commitSuffix+locatorWB, "testdata/commit_ticketed.json")

	if _, err := booking.NewService(srv.Client()).Issue(context.Background(), locator); err != nil {
		t.Fatal(err)
	}
	calls := srv.Calls()
	if len(calls) != 3 || !strings.Contains(calls[1].Body, `"e0e953d5-8afd-4e75-859f-d54f355b3d42"`) {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestCancelCancelsAllAndCommits(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodPost, fromLocator, "testdata/workbench_from_locator.json")
	srv.HandleFile(http.MethodPost, "/cancelitems", "testdata/cancel_items.json")
	srv.HandleFile(http.MethodPost, commitSuffix+locatorWB, "testdata/commit_cancelled.json")

	r, err := booking.NewService(srv.Client()).Cancel(context.Background(), locator)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Legs) != 0 || !r.Total.IsZero() || r.Locator != "CN015B" {
		t.Errorf("cancelled = %+v", r)
	}
	if !strings.Contains(srv.Calls()[1].Body, `"cancelAllInd":true`) {
		t.Errorf("cancel body = %s", srv.Calls()[1].Body)
	}
}

func TestGetUnknownLocatorIsNotFound(t *testing.T) {
	srv := travelporttest.New(t)
	srv.Handle(http.MethodGet, commitSuffix+"ZZZZZZ", travelporttest.Reply{Status: http.StatusNotFound,
		Body: `{"ReservationResponse":{"transactionId":"tx1","Result":{"Error":[{"StatusCode":404,"Message":"NO MATCH FOR RECORD LOCATOR"}]}}}`})
	_, err := booking.NewService(srv.Client()).Get(context.Background(), "ZZZZZZ")
	var apiErr *apierr.APIError
	if !errors.Is(err, apierr.ErrNotFound) || !errors.As(err, &apiErr) || apiErr.TransactionID != "tx1" {
		t.Fatalf("err = %v, want ErrNotFound with the transaction id", err)
	}
	if _, err := booking.NewService(srv.Client()).Get(context.Background(), "../x"); !errors.Is(err, apierr.ErrValidation) {
		t.Errorf("bad locator err = %v", err)
	}
}

func TestGetReadsATicketedRoundTrip(t *testing.T) {
	srv := travelporttest.New(t)
	srv.HandleFile(http.MethodGet, commitSuffix+heldLocator, "testdata/retrieve_roundtrip.json")
	r, err := booking.NewService(srv.Client()).Get(context.Background(), heldLocator)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tickets) != 2 || len(r.Travelers) != 2 || r.Travelers[0].Surname == "" || r.Travelers[0].Passport == nil {
		t.Errorf("reservation = %+v", r)
	}
}
