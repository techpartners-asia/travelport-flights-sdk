// Package tickets reads and voids issued e-tickets. Issuing them is part of
// booking, because a ticket is issued against a reservation.
package tickets

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/mapping"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport/dto"
)

const ticketsPath = "/air/ticket/tickets/"

var ticketNumber = regexp.MustCompile(`^\d{13}$`)

// Service reads and voids tickets. Obtain one from the SDK client.
type Service interface {
	// Get returns a ticket by its 13-digit number.
	Get(ctx context.Context, number string) (*Ticket, error)
	// Void voids a ticket, which airlines allow only on the day of issue.
	// Against production it reverses a sale.
	Void(ctx context.Context, number string) error
}

type service struct {
	client *travelport.Client
}

// NewService returns the tickets service backed by client.
func NewService(client *travelport.Client) Service {
	return &service{client: client}
}

func (s *service) Get(ctx context.Context, number string) (*Ticket, error) {
	if err := validNumber(number); err != nil {
		return nil, err
	}
	resp, err := travelport.Do[dto.TicketListResponseWrapper](ctx, s.client, travelport.Request{
		Op: "ticket display", Method: http.MethodGet, Path: ticketsPath + url.PathEscape(number),
	})
	if err != nil {
		return nil, err
	}
	if resp.TicketListResponse == nil || len(resp.TicketListResponse.TicketID) == 0 {
		return nil, travelport.Rejected(resp, "no ticket returned")
	}
	t := mapTicket(resp.TicketListResponse.TicketID[0])
	if t.Number == "" {
		t.Number = number
	}
	return &t, nil
}

func (s *service) Void(ctx context.Context, number string) error {
	if err := validNumber(number); err != nil {
		return err
	}
	// The DevKit's void sends an empty update; the endpoint's default is void.
	_, err := travelport.Do[dto.TicketIDResponseWrapper](ctx, s.client, travelport.Request{
		Op: "void ticket", Method: http.MethodPut, Path: ticketsPath + "updatestatus/" + url.PathEscape(number),
		Body: map[string]any{"TicketQueryUpdateTicket": struct{}{}},
	})
	return err
}

func validNumber(number string) error {
	if !ticketNumber.MatchString(number) {
		return apierr.Invalidf("number", "%q is not a 13-digit ticket number", number)
	}
	return nil
}

func mapTicket(t dto.Ticket) Ticket {
	out := Ticket{
		Number:            mapping.ID(t.Identifier),
		PassengerType:     t.PassengerTypeCode,
		ValidatingCarrier: t.ValidatingCarrier,
		Restrictions:      t.Restrictions,
	}
	if t.ReservationLocator != nil {
		out.Locator = t.ReservationLocator.Value
	}
	if t.PersonName != nil {
		out.PassengerName = strings.TrimSpace(t.PersonName.Given + " " + t.PersonName.Surname)
	}
	if p := t.TicketPrice; p != nil {
		out.Base = mapping.Amount(p.Base, p.CurrencyCode)
		out.Total = mapping.Amount(p.Total, p.CurrencyCode)
		out.FareCalculation = p.FareBreakdown
	}
	if t.AgencyInfo != nil {
		out.IssuedOn, _ = time.Parse(mapping.DateLayout, t.AgencyInfo.TicketedDate)
	}
	for _, s := range t.TicketSegment {
		c := Coupon{
			Flight:       strings.ToUpper(s.Carrier) + s.Number,
			BookingClass: s.ClassOfService,
			FareBasis:    s.FareBasisCode,
			Status:       string(s.Status),
		}
		if s.Departure != nil {
			c.From, c.Departure = s.Departure.Location, mapping.LocalTime(s.Departure.Date, s.Departure.Time)
		}
		if s.Arrival != nil {
			c.To = s.Arrival.Location
		}
		out.Coupons = append(out.Coupons, c)
	}
	return out
}
