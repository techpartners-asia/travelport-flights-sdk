// Package mapping holds the translations between the itinerary shared kernel
// and Travelport's wire shapes that more than one context needs: offers prices
// an itinerary, booking adds the same itinerary to a workbench.
package mapping

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport/dto"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/money"
)

const (
	// DateLayout is Travelport's date format.
	DateLayout = "2006-01-02"
	timeLayout = "15:04:05"
)

// PassengerCriteria lists the passenger types with a non-zero count, children
// once per age. Without childAges every child is itinerary.DefaultChildAge.
func PassengerCriteria(p itinerary.Passengers, childAges []int) []dto.PassengerCriteria {
	var out []dto.PassengerCriteria
	add := func(t itinerary.PassengerType, n, age int) {
		if n > 0 {
			out = append(out, dto.PassengerCriteria{Type: "PassengerCriteria", Number: n, Age: age, PassengerTypeCode: string(t)})
		}
	}
	add(itinerary.Adult, p.Adults, 0)
	if len(childAges) == 0 {
		add(itinerary.Child, p.Children, itinerary.DefaultChildAge)
	}
	ages := slices.Clone(childAges)
	slices.Sort(ages)
	for i := 0; i < len(ages); {
		n := 1
		for i+n < len(ages) && ages[i+n] == ages[i] {
			n++
		}
		add(itinerary.Child, n, ages[i])
		i += n
	}
	add(itinerary.Infant, p.Infants, 0)
	return out
}

// ProductsQuery is the request that prices it, or adds it to a workbench:
// each leg pinned to its exact flights and booking classes, with live
// inventory checked.
func ProductsQuery(it itinerary.Itinerary) *dto.OfferQueryBuildFromProducts {
	legs := make([]dto.ProductCriteriaAir, 0, len(it.Legs))
	for i, leg := range it.Legs {
		criteria := make([]dto.SpecificFlightCriteria, 0, len(leg.Segments))
		for j, s := range leg.Segments {
			criteria = append(criteria, specificFlight(s, j+1))
		}
		legs = append(legs, dto.ProductCriteriaAir{Type: "ProductCriteriaAir", Sequence: i + 1, SpecificFlightCriteria: criteria})
	}
	validate := true
	return &dto.OfferQueryBuildFromProducts{
		Type: "OfferQueryBuildFromProducts",
		BuildFromProductsRequest: &dto.BuildFromProductsRequest{
			Type:               "BuildFromProductsRequestAir",
			PassengerCriteria:  PassengerCriteria(it.Passengers, it.ChildAges),
			ProductCriteriaAir: legs,
		},
		ValidateInventoryInd: &validate,
	}
}

func specificFlight(s itinerary.Segment, sequence int) dto.SpecificFlightCriteria {
	c := dto.SpecificFlightCriteria{
		Type:                   "SpecificFlightCriteria",
		Carrier:                s.Carrier,
		FlightNumber:           s.FlightNumber,
		DepartureDate:          formatDate(s.Departure),
		DepartureTime:          formatTime(s.Departure),
		ArrivalDate:            formatDate(s.Arrival),
		ArrivalTime:            formatTime(s.Arrival),
		From:                   s.From,
		To:                     s.To,
		Cabin:                  dto.CabinAirEnum(s.Cabin),
		ClassOfService:         s.BookingClass,
		BrandTier:              s.BrandTier,
		SegmentSequence:        sequence,
		AvailabilitySourceCode: dto.AvailabilitySourceCodeENUM(s.AvailabilitySource),
	}
	if s.Married {
		married := true
		c.BoundFlightsInd = &married
	}
	return c
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(DateLayout)
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(timeLayout)
}

// LocalTime joins Travelport's separate date and time into a wall-clock time.
// Either part missing or unreadable yields the zero time.
func LocalTime(date, clock string) time.Time {
	if date == "" {
		return time.Time{}
	}
	if clock == "" {
		t, _ := time.Parse(DateLayout, date)
		return t
	}
	t, err := time.Parse(DateLayout+"T"+timeLayout, date+"T"+clock)
	if err != nil {
		t, _ = time.Parse(DateLayout+"T15:04", date+"T"+clock)
	}
	return t
}

var isoDuration = regexp.MustCompile(`^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?)?$`)

// Duration parses Travelport's ISO-8601 durations such as "PT1H52M" or
// "P1DT2H". Anything else yields zero.
func Duration(iso string) time.Duration {
	m := isoDuration.FindStringSubmatch(iso)
	if m == nil {
		return 0
	}
	var d time.Duration
	for i, unit := range []time.Duration{24 * time.Hour, time.Hour, time.Minute} {
		if m[i+1] != "" {
			n, _ := strconv.Atoi(m[i+1])
			d += time.Duration(n) * unit
		}
	}
	return d
}

// Currency reads a CurrencyCode block, returning the code and its decimal
// places, or -1 when Travelport sent none. A decimalPlace of 0 decodes the same
// as an absent one, so a zero-decimal currency renders with two decimals: the
// value is still right.
func Currency(c *dto.CurrencyCode) (string, int) {
	if c == nil {
		return "", -1
	}
	if c.DecimalPlace == 0 {
		return c.Value, -1
	}
	return c.Value, c.DecimalPlace
}

// Amount converts v in the currency c.
func Amount(v float64, c *dto.CurrencyCode) money.Money {
	code, exp := Currency(c)
	return money.FromFloat(v, code, exp)
}

// ID reads an Identifier's value, tolerating nil.
func ID(id *dto.Identifier) string {
	if id == nil {
		return ""
	}
	return id.Value
}

// Flight is the part of Flight and FlightID a segment needs: the search
// reply references flights, the price reply embeds them, and the generated
// types differ.
type Flight struct {
	carrier, number, operating, equipment, duration, source string
	dep, arr                                                *dto.Departure
}

// FromFlight reads a reference-list flight.
func FromFlight(f dto.Flight) Flight {
	return Flight{
		carrier: f.Carrier, number: f.Number, operating: f.OperatingCarrier, equipment: f.Equipment,
		duration: f.Duration, source: string(f.AvailabilitySourceCode), dep: f.Departure, arr: arrival(f.Arrival),
	}
}

// FromFlightID reads a flight embedded in a product.
func FromFlightID(f *dto.FlightID) Flight {
	return Flight{
		carrier: f.Carrier, number: f.Number, operating: f.OperatingCarrier, equipment: f.Equipment,
		duration: f.Duration, source: string(f.AvailabilitySourceCode), dep: f.Departure, arr: arrival(f.Arrival),
	}
}

// arrival reads an Arrival as a Departure: the two have the same fields.
func arrival(a *dto.Arrival) *dto.Departure {
	if a == nil {
		return nil
	}
	d := dto.Departure(*a)
	return &d
}

// Segment builds a segment from a flight and the fare sold on it. tiers maps
// brand ids to tiers; nil uses the tier on the fare's own brand.
func Segment(f Flight, fp dto.FlightProduct, tiers map[string]int) itinerary.Segment {
	s := itinerary.Segment{
		Carrier:            f.carrier,
		FlightNumber:       f.number,
		Equipment:          f.equipment,
		Duration:           Duration(f.duration),
		Cabin:              itinerary.Cabin(fp.Cabin),
		BookingClass:       fp.ClassOfService,
		FareBasis:          fp.FareBasisCode,
		AvailabilitySource: f.source,
	}
	if f.operating != "" && f.operating != f.carrier {
		s.OperatingCarrier = f.operating
	}
	if f.dep != nil {
		s.From, s.FromTerminal, s.Departure = f.dep.Location, f.dep.Terminal, LocalTime(f.dep.Date, f.dep.Time)
	}
	if f.arr != nil {
		s.To, s.ToTerminal, s.Arrival = f.arr.Location, f.arr.Terminal, LocalTime(f.arr.Date, f.arr.Time)
	}
	if fp.Brand != nil {
		s.BrandTier = fp.Brand.Tier
		if tier, ok := tiers[fp.Brand.BrandRef]; ok {
			s.BrandTier = tier
		}
	}
	return s
}

// FlightProduct finds the fare on segment seq for passenger type ptc, falling
// back to the first passenger type when ptc is empty or absent.
func FlightProduct(pfs []dto.PassengerFlight, seq int, ptc string) dto.FlightProduct {
	for _, pf := range pfs {
		if ptc != "" && !strings.EqualFold(pf.PassengerTypeCode, ptc) {
			continue
		}
		for _, fp := range pf.FlightProduct {
			if containsInt(fp.SegmentSequence, seq) {
				return fp
			}
		}
	}
	if ptc != "" {
		return FlightProduct(pfs, seq, "")
	}
	return dto.FlightProduct{}
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
