// Package booking turns an offer into a reservation and manages it afterwards:
// hold, retrieve, ticket, cancel.
//
// Every write goes through a Travelport reservation workbench: open one, add
// to it, commit it. A failure after opening discards the workbench, so a
// half-built booking is never left behind.
package booking

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/mapping"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport/dto"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/offers"
)

const (
	sessionPath      = "/air/book/session/reservationworkbench"
	reservationsPath = "/air/book/reservation/reservations/"
	workbenchSegment = "/reservationworkbench/"
	locatorField     = "Locator"
	formOfPaymentRef = "formOfPayment_1"
	cashType         = "FormOfPaymentCash"
)

// HoldRequest asks for an offer to be booked without paying for it.
type HoldRequest struct {
	// Offer is what to book, normally the Offer of a PricedOffer.
	Offer offers.Offer
	// Travelers must match the offer's passenger counts by type. Children are
	// booked at the fare for their BirthDate, so price the offer with the same
	// ChildAges first or the total may differ.
	Travelers []Traveler
	// TicketBy, when set, asks Travelport to queue the booking for ticketing
	// by this time.
	TicketBy time.Time
}

func (r HoldRequest) validate() error {
	var errs apierr.ValidationErrors
	if err := r.Offer.Itinerary.Validate(); err != nil {
		var v apierr.ValidationErrors
		if errors.As(err, &v) {
			errs = append(errs, v...)
		}
	}
	for i, t := range r.Travelers {
		errs = append(errs, t.problems(i)...)
	}
	if count(r.Travelers) != r.Offer.Passengers {
		errs = errs.Append("Travelers", "must match the offer's passenger counts by type")
	}
	errs = append(errs, r.Offer.Passengers.ChildAgeProblems(r.childAges())...)
	return errs.OrNil()
}

// childAges are the children's ages on the day travel starts.
func (r HoldRequest) childAges() []int {
	var ages []int
	for _, t := range r.Travelers {
		if t.Type == itinerary.Child && !t.BirthDate.IsZero() && len(r.Offer.Legs) > 0 {
			ages = append(ages, ageOn(t.BirthDate, r.Offer.Legs[0].Departure()))
		}
	}
	return ages
}

// Service books and manages reservations. Obtain one from the SDK client.
// Against production it creates real bookings with airlines.
type Service interface {
	// Hold books the offer for the travellers and returns the reservation,
	// unpaid. Airlines release unpaid bookings at PaymentTimeLimit.
	Hold(ctx context.Context, req HoldRequest) (*Reservation, error)
	// Get retrieves a reservation by locator. An unknown one is ErrNotFound.
	Get(ctx context.Context, locator string) (*Reservation, error)
	// Issue tickets the reservation, paid by the agency in cash, and returns
	// it with Tickets filled. Against production this is a sale.
	Issue(ctx context.Context, locator string) (*Reservation, error)
	// Cancel cancels every flight on the reservation. It does not void or
	// refund tickets already issued; use the tickets service first.
	Cancel(ctx context.Context, locator string) (*Reservation, error)
}

type service struct {
	client *travelport.Client
}

// NewService returns the booking service backed by client.
func NewService(client *travelport.Client) Service {
	return &service{client: client}
}

func (s *service) Hold(ctx context.Context, req HoldRequest) (*Reservation, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}
	wb, err := s.open(ctx, travelport.Request{Op: "open workbench", Path: sessionPath, Body: &dto.ReservationID{Type: "ReservationID"}})
	if err != nil {
		return nil, err
	}
	booked := req.Offer.Itinerary
	booked.ChildAges = req.childAges()
	return s.within(ctx, wb.id, func() (*Reservation, error) {
		for i, t := range req.Travelers {
			if _, err := travelport.Do[dto.TravelerResponseWrapper](ctx, s.client, travelport.Request{
				Op: "add traveler", Path: workbench("air/book/traveler", wb.id, "/travelers"), Body: wireTraveler(t, i),
			}); err != nil {
				return nil, err
			}
		}
		added, err := travelport.Do[dto.OfferListResponseWrapper](ctx, s.client, travelport.Request{
			Op: "add offer", Path: workbench("air/book/airoffer", wb.id, "/offers/buildfromproducts"), Body: mapping.ProductsQuery(booked),
		})
		if err != nil {
			return nil, err
		}
		if added.OfferListResponse == nil || len(added.OfferListResponse.OfferID) == 0 {
			return nil, travelport.Rejected(added, "offer was not added to the workbench")
		}
		commit := newCommit()
		if !req.TicketBy.IsZero() {
			commit.Notification = []dto.Notification{{Type: "Notification", Date: req.TicketBy.Format(mapping.DateLayout)}}
		}
		return s.commit(ctx, wb.id, commit)
	})
}

func (s *service) Get(ctx context.Context, locator string) (*Reservation, error) {
	if err := validLocator(locator); err != nil {
		return nil, err
	}
	resp, err := travelport.Do[dto.ReservationResponseWrapper](ctx, s.client, travelport.Request{
		Op: "retrieve", Method: http.MethodGet, Path: reservationsPath + url.PathEscape(locator),
	})
	if err != nil {
		return nil, err
	}
	return reservationOf(resp)
}

func (s *service) Issue(ctx context.Context, locator string) (*Reservation, error) {
	wb, err := s.fromLocator(ctx, locator)
	if err != nil {
		return nil, err
	}
	return s.within(ctx, wb.id, func() (*Reservation, error) {
		fop, err := s.cash(ctx, wb)
		if err != nil {
			return nil, err
		}
		for i, o := range wb.offers {
			if _, err := travelport.Do[dto.PaymentResponseWrapper](ctx, s.client, travelport.Request{
				Op: "add payment", Path: workbench("air/paymentoffer", wb.id, "/payments"),
				Body: payment(o, i, fop),
			}); err != nil {
				return nil, err
			}
		}
		resp, err := s.send(ctx, wb.id, newCommit())
		if err != nil {
			return nil, err
		}
		r, err := reservationOf(resp)
		if err == nil && !r.Ticketed() {
			// The host can refuse ticketing in a 200 reply (e.g. INVALID ND LINKAGE).
			return nil, travelport.Rejected(resp, "no ticket was issued")
		}
		return r, err
	})
}

// cash is the cash form of payment to pay with. An issue the host refused leaves
// its own on the booking, and adding it again is refused as a duplicate.
func (s *service) cash(ctx context.Context, wb *openWorkbench) (*dto.FormOfPaymentIdentifier, error) {
	for _, f := range wb.formsOfPayment {
		if f.Type == cashType && f.Identifier != nil {
			return &dto.FormOfPaymentIdentifier{Id: f.Id, FormOfPaymentRef: f.FormOfPaymentRef, Identifier: f.Identifier}, nil
		}
	}
	fop, err := travelport.Do[dto.FormOfPaymentResponseWrapper](ctx, s.client, travelport.Request{
		Op: "add form of payment", Path: workbench("air/payment", wb.id, "/formofpayment"),
		Body: &dto.FormOfPaymentID{Type: cashType, Id: formOfPaymentRef, FormOfPaymentRef: formOfPaymentRef},
	})
	if err != nil {
		return nil, err
	}
	if fop.FormOfPaymentResponse == nil || fop.FormOfPaymentResponse.FormOfPayment == nil {
		return nil, travelport.Rejected(fop, "form of payment was not added")
	}
	return &dto.FormOfPaymentIdentifier{
		Id: formOfPaymentRef, FormOfPaymentRef: formOfPaymentRef, Identifier: fop.FormOfPaymentResponse.FormOfPayment.Identifier,
	}, nil
}

func (s *service) Cancel(ctx context.Context, locator string) (*Reservation, error) {
	wb, err := s.fromLocator(ctx, locator)
	if err != nil {
		return nil, err
	}
	return s.within(ctx, wb.id, func() (*Reservation, error) {
		all := true
		if _, err := travelport.Do[dto.ReservationResponseWrapper](ctx, s.client, travelport.Request{
			Op: "cancel items", Path: workbench("book", wb.id, "/reservations/cancelitems"),
			Body: &dto.CancelRequest{Type: "CancelRequest", CancelAllInd: &all},
		}); err != nil {
			return nil, err
		}
		return s.commit(ctx, wb.id, newCommit())
	})
}

// openWorkbench is an open workbench, the offers it holds and the forms of
// payment already on the booking.
type openWorkbench struct {
	id             string
	offers         []dto.Offer
	formsOfPayment []dto.FormOfPaymentID
}

func (s *service) open(ctx context.Context, req travelport.Request) (*openWorkbench, error) {
	resp, err := travelport.Do[dto.ReservationResponseWrapper](ctx, s.client, req)
	if err != nil {
		return nil, err
	}
	if resp.ReservationResponse == nil || resp.ReservationResponse.Reservation == nil || mapping.ID(resp.ReservationResponse.Reservation.Identifier) == "" {
		return nil, travelport.Rejected(resp, "no workbench opened")
	}
	r := resp.ReservationResponse.Reservation
	return &openWorkbench{id: r.Identifier.Value, offers: r.Offer, formsOfPayment: r.FormOfPayment}, nil
}

func (s *service) fromLocator(ctx context.Context, locator string) (*openWorkbench, error) {
	if err := validLocator(locator); err != nil {
		return nil, err
	}
	return s.open(ctx, travelport.Request{
		Op: "open workbench from locator", Path: sessionPath + "/buildfromlocator", Query: url.Values{locatorField: {locator}},
	})
}

// within runs the steps on an open workbench, discarding it if they fail so
// nothing half-done is committed later by someone else's session.
func (s *service) within(ctx context.Context, id string, steps func() (*Reservation, error)) (*Reservation, error) {
	r, err := steps()
	if err != nil {
		// Best effort: a workbench left open expires on its own.
		_, _ = travelport.Do[struct{}](context.WithoutCancel(ctx), s.client, travelport.Request{
			Op: "ignore workbench", Method: http.MethodDelete, Path: sessionPath + "/" + url.PathEscape(id),
		})
	}
	return r, err
}

func (s *service) commit(ctx context.Context, id string, body *dto.ReservationQueryCommitReservation) (*Reservation, error) {
	resp, err := s.send(ctx, id, body)
	if err != nil {
		return nil, err
	}
	return reservationOf(resp)
}

func (s *service) send(ctx context.Context, id string, body *dto.ReservationQueryCommitReservation) (*dto.ReservationResponseWrapper, error) {
	return travelport.Do[dto.ReservationResponseWrapper](ctx, s.client, travelport.Request{
		Op: "commit", Path: reservationsPath + url.PathEscape(id), Body: body,
	})
}

func reservationOf(resp *dto.ReservationResponseWrapper) (*Reservation, error) {
	if resp.ReservationResponse == nil || resp.ReservationResponse.Reservation == nil {
		return nil, travelport.Rejected(resp, "no reservation returned")
	}
	return mapReservation(resp.ReservationResponse.Reservation), nil
}

// workbench builds "/<service>/reservationworkbench/<id><suffix>".
func workbench(service, id, suffix string) string {
	return "/" + service + workbenchSegment + url.PathEscape(id) + suffix
}

func payment(o dto.Offer, i int, fop *dto.FormOfPaymentIdentifier) *dto.Payment {
	p := &dto.Payment{
		Type:                    "Payment",
		Id:                      "payment_" + itoa(i+1),
		FormOfPaymentIdentifier: fop,
		OfferIdentifier:         []dto.OfferIdentifier{{Id: o.Id, OfferRef: o.Id, Identifier: o.Identifier}},
	}
	if o.Price != nil {
		total := offerTotal(o)
		p.Amount = &dto.CurrencyAmount{Code: total.Currency, MinorUnit: total.Exponent, CurrencySource: "Charged", Value: total.Float64()}
	}
	return p
}

func validLocator(locator string) error {
	if len(locator) < 5 || len(locator) > 8 || strings.ContainsAny(locator, "/?# ") {
		return apierr.Invalidf(locatorField, "%q is not a record locator", locator)
	}
	return nil
}

func newCommit() *dto.ReservationQueryCommitReservation {
	return &dto.ReservationQueryCommitReservation{Type: "ReservationQueryCommitReservation"}
}
