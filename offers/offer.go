package offers

import (
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/money"
)

// Offer is one priced journey from a search: every leg, the fare on each, and
// the price for all travellers.
//
// Search prices are indicative. Price the offer before booking it; that is
// when Travelport checks seats and returns the rules.
type Offer struct {
	// ID identifies the offer within its search result. It is not a
	// Travelport id and does not survive a new search.
	ID string
	itinerary.Itinerary
	Price Price
	// Brands are the fare families, one per leg in leg order. A leg with an
	// unbranded fare has the zero Brand.
	Brands []Brand
	// Refund is what the fare families say about refunds. The rules returned
	// by Price are authoritative.
	Refund Refundability
}

// Brand is a fare family, e.g. "Economy Flex".
type Brand struct {
	Name string
	Tier int
}

// Refundability is whether a fare can be refunded.
type Refundability int

// The refund verdicts. Unknown is the zero value, because a fare with no
// stated rule must not read as refundable.
const (
	RefundUnknown Refundability = iota
	Refundable
	NonRefundable
)

// Price is what an offer costs.
type Price struct {
	// Total is for every traveller: Base + Taxes + Fees.
	Total, Base, Taxes, Fees money.Money
	// PerPassenger breaks the price down by passenger type.
	PerPassenger []PassengerPrice
}

// PassengerPrice is one passenger type's fare. Amounts are per traveller;
// multiply by Count for the type's share of the total.
type PassengerPrice struct {
	Type  itinerary.PassengerType
	Count int
	Base  money.Money
	Taxes money.Money
	Total money.Money
	// TaxItems are the individual taxes, when Travelport itemised them.
	TaxItems []Tax
	// FareCalculation is the IATA fare construction line, when returned.
	FareCalculation string
}

// Tax is one tax or charge, e.g. "US" 59.30.
type Tax struct {
	Code   string
	Amount money.Money
}

// PricedOffer is an offer Travelport has re-priced against live inventory,
// with the fare rules that apply. It is what to show on the checkout page.
type PricedOffer struct {
	Offer
	// ValidatingCarrier is the airline that issues the ticket.
	ValidatingCarrier string
	Penalties         []Penalties
	Baggage           []Baggage
	// PaymentTimeLimit is the deadline to ticket at this price, when given.
	PaymentTimeLimit time.Time
}

// Penalties are the change and cancel rules for some passenger types.
type Penalties struct {
	// PassengerTypes these rules cover. Empty means every traveller.
	PassengerTypes []itinerary.PassengerType
	Change         []Penalty
	Cancel         []Penalty
}

// Penalty is one rule: whether the change or cancellation is permitted, and
// what it costs.
type Penalty struct {
	Permitted bool
	// Amount is a flat fee, when the rule states one.
	Amount *money.Money
	// Percent is a share of the fare, when the rule states one.
	Percent float64
	// When are Travelport's timing qualifiers, e.g. "BeforeDeparture".
	When []string
}

// onlyAfterDeparture reports a rule that says nothing about a passenger who
// cancels in time. A rule without qualifiers applies always.
func (p Penalty) onlyAfterDeparture() bool {
	for _, w := range p.When {
		if w != "AfterDeparture" && w != "NoShow" {
			return false
		}
	}
	return len(p.When) > 0
}

// Baggage is one bag allowance.
type Baggage struct {
	// PassengerTypes it applies to. Empty means every traveller.
	PassengerTypes []itinerary.PassengerType
	// Kind is Travelport's bag type, e.g. "FirstCheckedBag", "CarryOn".
	Kind string
	// Allowance is the allowance as the airline files it, e.g. "1P" or "20K".
	Allowance string
	// Description is the free text on the bag, e.g. "UPTO50LB/23KG".
	Description string
	// Segments are the 1-based segment sequences it covers; empty means all.
	Segments []int
}

// RefundFor summarises Penalties for one passenger type cancelling before
// departure: non-refundable when any cancel rule forbids it or takes the whole
// fare, refundable when a rule permits it, unknown otherwise.
func (p PricedOffer) RefundFor(t itinerary.PassengerType) Refundability {
	verdict := RefundUnknown
	for _, set := range p.Penalties {
		if !covers(set.PassengerTypes, t) {
			continue
		}
		for _, c := range set.Cancel {
			if c.onlyAfterDeparture() {
				continue
			}
			if !c.Permitted || c.Percent >= 100 {
				return NonRefundable
			}
			verdict = Refundable
		}
	}
	return verdict
}

func covers(types []itinerary.PassengerType, t itinerary.PassengerType) bool {
	if len(types) == 0 {
		return true
	}
	for _, x := range types {
		if x == t {
			return true
		}
	}
	return false
}
