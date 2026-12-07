package booking

import (
	"strconv"
	"strings"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/internal/mapping"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport/dto"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/money"
)

// gdsSource is the locator source of the Travelport record itself; every
// other source is an airline.
const gdsSource = "1G"

func itoa(i int) string { return strconv.Itoa(i) }

// wireTraveler is the add-traveler request.
func wireTraveler(t Traveler, i int) *dto.Traveler {
	w := &dto.Traveler{
		Type:              "Traveler",
		Id:                "trav_" + itoa(i+1),
		PassengerTypeCode: string(t.Type),
		Gender:            dto.GenderEnum(t.Gender),
		BirthDate:         dateOrEmpty(t.BirthDate),
		PersonName:        &dto.PersonName{Type: "PersonNameDetail", Given: t.GivenName, Surname: t.Surname},
	}
	if t.Email != "" {
		w.Email = []dto.Email{{Value: t.Email}}
	}
	if t.Phone != nil {
		w.Telephone = []dto.Telephone{{Type: "Telephone", Id: "telephone_" + itoa(i+1), CountryAccessCode: t.Phone.CountryCode, PhoneNumber: t.Phone.Number, Role: "Home"}}
	}
	if p := t.Passport; p != nil {
		w.TravelDocument = []dto.TravelDocument{{
			Type:         "TravelDocumentDetail",
			DocNumber:    p.Number,
			DocType:      "Passport",
			ExpireDate:   dateOrEmpty(p.Expiry),
			IssueCountry: p.IssuingCountry,
			Nationality:  p.Nationality,
			BirthDate:    w.BirthDate,
			Gender:       w.Gender,
			PersonName:   &dto.PersonName{Type: "PersonName", Given: t.GivenName, Surname: t.Surname},
		}}
	}
	return w
}

func dateOrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(mapping.DateLayout)
}

// mapReservation reads a reservation reply: a commit, a retrieve, or a
// workbench built from a locator.
func mapReservation(r *dto.ReservationID) *Reservation {
	out := &Reservation{}
	if r == nil {
		return out
	}
	flights := map[string]string{} // flight id -> designator, to read statuses
	for _, o := range r.Offer {
		for _, p := range o.Product {
			out.Legs = append(out.Legs, bookedLeg(p, flights))
		}
		out.Total = addMoney(out.Total, offerTotal(o))
		for _, t := range o.TermsAndConditionsFull {
			if out.PaymentTimeLimit.IsZero() && t.PaymentTimeLimit != "" {
				out.PaymentTimeLimit, _ = time.Parse(time.RFC3339, t.PaymentTimeLimit)
			}
		}
	}
	for _, t := range r.Traveler {
		out.Travelers = append(out.Travelers, readTraveler(t))
	}
	for _, rc := range r.Receipt {
		readReceipt(rc, flights, out)
	}
	return out
}

func bookedLeg(p dto.ProductID, flights map[string]string) itinerary.Leg {
	var leg itinerary.Leg
	for _, fs := range p.FlightSegment {
		if fs.Flight == nil {
			continue
		}
		s := mapping.Segment(mapping.FromFlightID(fs.Flight), mapping.FlightProduct(p.PassengerFlight, fs.Sequence, ""), nil)
		flights[fs.Flight.Id] = s.FlightDesignator()
		leg.Segments = append(leg.Segments, s)
	}
	return leg
}

func offerTotal(o dto.Offer) money.Money {
	if o.Price == nil {
		return money.Money{}
	}
	return mapping.Amount(o.Price.TotalPrice, o.Price.CurrencyCode)
}

// addMoney sums offer totals. Every offer on a booking is priced in the same
// currency; one that is not is left out rather than added across currencies.
func addMoney(sum, m money.Money) money.Money {
	if sum.Currency == "" {
		return m
	}
	if m.Currency != sum.Currency || m.Exponent != sum.Exponent {
		return sum
	}
	sum.Minor += m.Minor
	return sum
}

func readTraveler(t dto.Traveler) Traveler {
	out := Traveler{
		Type:   itinerary.PassengerType(t.PassengerTypeCode),
		Gender: Gender(t.Gender),
	}
	out.BirthDate, _ = time.Parse(mapping.DateLayout, t.BirthDate)
	if t.PersonName != nil {
		out.GivenName, out.Surname = t.PersonName.Given, t.PersonName.Surname
	}
	if len(t.Email) > 0 {
		out.Email = t.Email[0].Value
	}
	if len(t.Telephone) > 0 {
		out.Phone = &Phone{CountryCode: t.Telephone[0].CountryAccessCode, Number: t.Telephone[0].PhoneNumber}
	}
	for _, d := range t.TravelDocument {
		if strings.EqualFold(string(d.DocType), "Passport") {
			expiry, _ := time.Parse(mapping.DateLayout, d.ExpireDate)
			out.Passport = &Passport{Number: d.DocNumber, IssuingCountry: d.IssueCountry, Nationality: d.Nationality, Expiry: expiry}
			break
		}
	}
	return out
}

// readReceipt folds one receipt into out: a hold confirmation carries a
// locator and segment statuses, a payment receipt carries tickets.
func readReceipt(rc dto.Receipt, flights map[string]string, out *Reservation) {
	if c := rc.Confirmation; c != nil {
		readLocator(c.Locator, out)
		readStatuses(c.OfferStatus, flights, out)
	}
	for _, d := range rc.Document {
		if d.Number != "" {
			out.Tickets = append(out.Tickets, readDocument(d, out.Total.Currency))
		}
	}
}

func readLocator(l *dto.Locator, out *Reservation) {
	if l == nil || l.Value == "" {
		return
	}
	if l.Source == gdsSource || (out.Locator == "" && l.Source == "") {
		out.Locator = l.Value
		return
	}
	out.AirlineLocators = append(out.AirlineLocators, AirlineLocator{Carrier: l.Source, Locator: l.Value})
}

func readStatuses(s *dto.OfferStatus, flights map[string]string, out *Reservation) {
	if s == nil {
		return
	}
	for _, st := range s.StatusAir {
		for _, ref := range st.FlightRefs {
			out.Statuses = append(out.Statuses, SegmentStatus{Flight: flights[ref], Code: st.Code, Confirmed: strings.EqualFold(string(st.Value), "Confirmed")})
		}
	}
}

// readDocument reads a ticket. Its amount usually omits the currency, which is
// then the booking's.
func readDocument(d dto.Document, currency string) Ticket {
	t := Ticket{Number: d.Number}
	if d.Amount != nil {
		t.Total = mapping.Amount(d.Amount.Total, d.Amount.CurrencyCode)
		if t.Total.Currency == "" {
			t.Total.Currency = currency
		}
	}
	return t
}
