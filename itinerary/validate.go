package itinerary

import "github.com/techpartners-asia/travelport-flights-sdk/apierr"

// maxSeated is Travelport's limit on travellers in one booking, infants on a
// lap excluded.
const maxSeated = 9

// maxChildAge only catches mistakes: from about 12, varying by airline,
// Travelport answers with the adult fare.
const maxChildAge = 17

// Validate reports every problem with the counts.
func (p Passengers) Validate() error { return p.Problems().OrNil() }

// Problems lists every problem with the counts, for a caller collecting its own.
func (p Passengers) Problems() apierr.ValidationErrors {
	var errs apierr.ValidationErrors
	if p.Adults < 1 {
		errs = errs.Append("Passengers.Adults", "needs at least one adult")
	}
	if p.Children < 0 || p.Infants < 0 {
		errs = errs.Append("Passengers", "counts must not be negative")
	}
	if p.Infants > p.Adults {
		errs = errs.Append("Passengers.Infants", "each infant needs an adult's lap")
	}
	if p.Adults+p.Children > maxSeated {
		errs = append(errs, apierr.Invalidf("Passengers", "at most %d seated travellers", maxSeated))
	}
	return errs
}

// ChildAgeProblems lists every problem with the children's ages, which may be
// left out altogether.
func (p Passengers) ChildAgeProblems(ages []int) apierr.ValidationErrors {
	var errs apierr.ValidationErrors
	if len(ages) > 0 && len(ages) != p.Children {
		errs = append(errs, apierr.Invalidf("ChildAges", "has %d ages for %d children", len(ages), p.Children))
	}
	for _, age := range ages {
		if age < 1 || age > maxChildAge {
			errs = append(errs, apierr.Invalidf("ChildAges", "%d is not between 1 and %d", age, maxChildAge))
		}
	}
	return errs
}

// Validate checks the itinerary has what Travelport needs to price or book it
// again: travellers, and every segment's flight and booking class.
func (it Itinerary) Validate() error {
	errs := append(it.Passengers.Problems(), it.Passengers.ChildAgeProblems(it.ChildAges)...)
	if len(it.Legs) == 0 {
		errs = errs.Append("Legs", "needs at least one leg")
	}
	for i, leg := range it.Legs {
		if len(leg.Segments) == 0 {
			errs = append(errs, apierr.Invalidf("Legs", "leg %d has no segments", i+1))
		}
		for j, s := range leg.Segments {
			if s.Carrier == "" || s.FlightNumber == "" || s.BookingClass == "" || s.Departure.IsZero() {
				errs = append(errs, apierr.Invalidf("Legs", "leg %d segment %d needs Carrier, FlightNumber, BookingClass and Departure", i+1, j+1))
			}
		}
	}
	return errs.OrNil()
}
