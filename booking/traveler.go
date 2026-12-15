package booking

import (
	"strings"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
)

// Gender as Travelport records it on the name and travel document.
type Gender string

// Genders Travelport accepts.
const (
	Male   Gender = "Male"
	Female Gender = "Female"
)

// Traveler is a person on the reservation.
type Traveler struct {
	Type itinerary.PassengerType
	// GivenName and Surname as printed in the passport. Travelport upper-cases
	// them.
	GivenName, Surname string
	Gender             Gender
	// BirthDate is required for children and infants, whose fares depend on
	// age, and for any traveller with a Passport.
	BirthDate time.Time
	Email     string
	Phone     *Phone
	// Passport is the document airlines need for secure-flight data. Required
	// on most international routes.
	Passport *Passport
}

// Phone is a contact number.
type Phone struct {
	// CountryCode is the dialling code without "+", e.g. "976".
	CountryCode string
	Number      string
}

// Passport is a traveller's passport.
type Passport struct {
	Number string
	// IssuingCountry and Nationality are ISO 3166 alpha-2 codes, e.g. "MN".
	IssuingCountry string
	Nationality    string
	Expiry         time.Time
}

func (t Traveler) problems(i int) apierr.ValidationErrors {
	var errs apierr.ValidationErrors
	field := func(name string) string { return "Travelers[" + itoa(i) + "]." + name }
	if strings.TrimSpace(t.GivenName) == "" || strings.TrimSpace(t.Surname) == "" {
		errs = errs.Append(field("GivenName"), "and Surname are required")
	}
	switch t.Type {
	case itinerary.Adult:
	case itinerary.Child, itinerary.Infant:
		if t.BirthDate.IsZero() {
			errs = errs.Append(field("BirthDate"), "is required for a child or infant")
		}
	default:
		errs = append(errs, apierr.Invalidf(field("Type"), "%q is not ADT, CNN or INF", t.Type))
	}
	if t.Gender != "" && t.Gender != Male && t.Gender != Female {
		errs = append(errs, apierr.Invalidf(field("Gender"), "%q is not Male or Female", t.Gender))
	}
	if p := t.Passport; p != nil && (p.Number == "" || p.IssuingCountry == "" || p.Expiry.IsZero() || t.BirthDate.IsZero() || t.Gender == "") {
		errs = errs.Append(field("Passport"), "needs Number, IssuingCountry, Expiry, and the traveller's BirthDate and Gender")
	}
	return errs
}

// ageOn is the age in whole years on day.
func ageOn(birth, day time.Time) int {
	age := day.Year() - birth.Year()
	if day.Month() < birth.Month() || (day.Month() == birth.Month() && day.Day() < birth.Day()) {
		age--
	}
	return age
}

// count tallies travellers by type, to check them against the offer.
func count(ts []Traveler) itinerary.Passengers {
	var p itinerary.Passengers
	for _, t := range ts {
		switch t.Type {
		case itinerary.Adult:
			p.Adults++
		case itinerary.Child:
			p.Children++
		case itinerary.Infant:
			p.Infants++
		}
	}
	return p
}
