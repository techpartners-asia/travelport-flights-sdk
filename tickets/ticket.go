package tickets

import (
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/money"
)

// Ticket is an e-ticket as the issuing system holds it.
type Ticket struct {
	Number string
	// Locator is the Travelport record the ticket was issued from.
	Locator       string
	PassengerName string
	PassengerType string
	// ValidatingCarrier is the issuing airline's numeric code, e.g. "001".
	ValidatingCarrier string
	Coupons           []Coupon
	Base, Total       money.Money
	// FareCalculation is the IATA fare construction line.
	FareCalculation string
	// Restrictions are the endorsements printed on the ticket.
	Restrictions []string
	IssuedOn     time.Time
}

// Coupon is one flight on the ticket.
type Coupon struct {
	// Flight is the designator, e.g. "AA2833".
	Flight       string
	From, To     string
	Departure    time.Time
	BookingClass string
	FareBasis    string
	// Status is the coupon status, e.g. "OpenForUse", "Void", "Refunded".
	Status string
}

// Open reports whether any coupon can still be flown or exchanged.
func (t Ticket) Open() bool {
	for _, c := range t.Coupons {
		if c.Status == "OpenForUse" {
			return true
		}
	}
	return false
}
