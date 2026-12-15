// Package itinerary is the shared kernel of flights: who travels, and on which
// flights. Offers produce an itinerary, booking reserves it, ticketing issues
// it, so it belongs to none of them.
package itinerary

import (
	"strings"
	"time"
)

// PassengerType is a Travelport passenger type code.
type PassengerType string

// The passenger types the SDK searches with.
const (
	Adult  PassengerType = "ADT"
	Child  PassengerType = "CNN"
	Infant PassengerType = "INF"
)

// Cabin is a cabin class as Travelport spells it.
type Cabin string

// Cabins Travelport accepts.
const (
	Economy        Cabin = "Economy"
	PremiumEconomy Cabin = "PremiumEconomy"
	Business       Cabin = "Business"
	First          Cabin = "First"
)

// IsValid reports whether c is a known cabin. Empty is valid and means any.
func (c Cabin) IsValid() bool {
	switch c {
	case "", Economy, PremiumEconomy, Business, First:
		return true
	}
	return false
}

// Passengers counts travellers by type.
type Passengers struct {
	Adults   int
	Children int
	Infants  int
}

// DefaultChildAge stands in for a child whose age is not given. Travelport
// prices a child sent without an age at the adult fare.
const DefaultChildAge = 8

// Total is everyone, infants included.
func (p Passengers) Total() int { return p.Adults + p.Children + p.Infants }

// Of returns the count for a passenger type.
func (p Passengers) Of(t PassengerType) int {
	switch t {
	case Adult:
		return p.Adults
	case Child:
		return p.Children
	case Infant:
		return p.Infants
	}
	return 0
}

// Itinerary is a set of travellers on a set of flights: what an offer prices
// and a reservation holds.
type Itinerary struct {
	Passengers Passengers
	// ChildAges are the children's ages when travel starts, one per child.
	// Empty prices every child at DefaultChildAge.
	ChildAges []int
	// Legs are the journey's directional parts: one for one-way, two for a
	// round trip, one per city pair for multi-city.
	Legs []Leg
}

// Leg is one origin-to-destination journey, possibly with connections.
type Leg struct {
	Segments []Segment
}

// Origin is the first segment's departure airport.
func (l Leg) Origin() string { return l.first().From }

// Destination is the last segment's arrival airport.
func (l Leg) Destination() string { return l.last().To }

// Departure is when the leg leaves, in local airport time.
func (l Leg) Departure() time.Time { return l.first().Departure }

// Arrival is when the leg lands, in local airport time.
func (l Leg) Arrival() time.Time { return l.last().Arrival }

// Stops is the number of connections.
func (l Leg) Stops() int {
	if len(l.Segments) == 0 {
		return 0
	}
	return len(l.Segments) - 1
}

// Duration sums the flight times of the segments. It excludes connection
// time, which local times across zones cannot give.
func (l Leg) Duration() time.Duration {
	var d time.Duration
	for _, s := range l.Segments {
		d += s.Duration
	}
	return d
}

func (l Leg) first() Segment {
	if len(l.Segments) == 0 {
		return Segment{}
	}
	return l.Segments[0]
}

func (l Leg) last() Segment {
	if len(l.Segments) == 0 {
		return Segment{}
	}
	return l.Segments[len(l.Segments)-1]
}

// Segment is one flight, and the booking class sold on it.
type Segment struct {
	// Carrier is the marketing airline, e.g. "QF".
	Carrier      string
	FlightNumber string
	// OperatingCarrier is set only when another airline flies it (codeshare).
	OperatingCarrier string
	From, To         string
	FromTerminal     string
	ToTerminal       string
	// Departure and Arrival are wall-clock times at the airport. Travelport
	// sends no zone, so the Location is UTC as a carrier only: compare them
	// within one airport, not across two.
	Departure, Arrival time.Time
	Duration           time.Duration
	Equipment          string

	Cabin Cabin
	// BookingClass is the reservation booking designator, e.g. "Y".
	BookingClass string
	FareBasis    string
	// BrandTier is the fare family's tier, which Travelport needs to price the
	// same brand again. Zero when the fare is unbranded.
	BrandTier int
	// AvailabilitySource is Travelport's availability source code for the
	// segment, echoed back when pricing and booking.
	AvailabilitySource string
	// Married reports that the airline sells this segment only together with
	// its neighbours (boundFlightsInd).
	Married bool
}

// FlightDesignator is "QF401".
func (s Segment) FlightDesignator() string {
	return strings.ToUpper(s.Carrier) + s.FlightNumber
}
