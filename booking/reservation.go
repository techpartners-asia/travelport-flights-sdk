package booking

import (
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/money"
)

// Reservation is a booking held in the Travelport GDS (a PNR).
type Reservation struct {
	// Locator is the Travelport record locator, e.g. "DVZ11L": the key to Get,
	// Cancel and Issue.
	Locator string
	// AirlineLocators are each airline's own reference for the booking, what a
	// traveller quotes at the airline's desk.
	AirlineLocators []AirlineLocator
	Travelers       []Traveler
	// Legs are the booked flights, in travel order.
	Legs []itinerary.Leg
	// Statuses report each segment's status, in the order of Legs' segments.
	Statuses []SegmentStatus
	// Total is the price of every offer on the booking. Zero once cancelled.
	Total money.Money
	// Tickets issued against the booking.
	Tickets []Ticket
	// PaymentTimeLimit is when the airline cancels the booking unless it is
	// ticketed. Zero when Travelport did not say.
	PaymentTimeLimit time.Time
}

// AirlineLocator is one airline's reference for the booking.
type AirlineLocator struct {
	Carrier string
	Locator string
}

// SegmentStatus is the airline's status for one booked flight.
type SegmentStatus struct {
	// Flight is the flight designator, e.g. "QF1551".
	Flight string
	// Code is the IATA status code, e.g. "HK" (confirmed), "UN" (unable).
	Code string
	// Confirmed reports Travelport's reading of Code.
	Confirmed bool
}

// Ticket is an e-ticket issued against the booking.
type Ticket struct {
	Number string
	Total  money.Money
}

// Confirmed reports whether every segment is confirmed. A booking with no
// statuses is not.
func (r Reservation) Confirmed() bool {
	if len(r.Statuses) == 0 {
		return false
	}
	for _, s := range r.Statuses {
		if !s.Confirmed {
			return false
		}
	}
	return true
}

// Ticketed reports whether any ticket has been issued.
func (r Reservation) Ticketed() bool { return len(r.Tickets) > 0 }
