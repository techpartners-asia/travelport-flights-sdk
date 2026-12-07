package offers

import (
	"strings"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/internal/mapping"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport/dto"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
)

// mapPriced turns a price reply into a PricedOffer. The reply's products
// follow the request's legs in order, so each replaces the searched leg; the
// searched leg is kept where the reply has none, so the result never loses a
// leg it was asked to price.
func mapPriced(o dto.OfferID, searched Offer) PricedOffer {
	out := PricedOffer{Offer: searched}
	out.Legs = append([]itinerary.Leg(nil), searched.Legs...)
	if o.Price != nil {
		out.Price = mapPrice(o.Price.CurrencyCode, o.Price.Base, o.Price.TotalTaxes, o.Price.TotalFees, o.Price.TotalPrice, o.Price.PriceBreakdown)
	}
	for i, p := range o.Product {
		if i < len(out.Legs) {
			out.Legs[i] = pricedLeg(p, out.Legs[i])
		}
	}
	var cur *dto.CurrencyCode
	if o.Price != nil {
		cur = o.Price.CurrencyCode
	}
	for _, t := range o.TermsAndConditionsFull {
		out.Penalties = append(out.Penalties, penaltiesOf(t.Penalties, cur)...)
		out.Baggage = append(out.Baggage, baggageOf(t.BaggageAllowance)...)
		if out.ValidatingCarrier == "" {
			out.ValidatingCarrier = validatingCarrier(t.ValidatingAirline)
		}
		if out.PaymentTimeLimit.IsZero() && t.PaymentTimeLimit != "" {
			out.PaymentTimeLimit, _ = time.Parse(time.RFC3339, t.PaymentTimeLimit)
		}
	}
	if out.ValidatingCarrier == "" && len(out.Legs) > 0 && len(out.Legs[0].Segments) > 0 {
		out.ValidatingCarrier = out.Legs[0].Segments[0].Carrier
	}
	return out
}

// pricedLeg reads the leg as priced: same flights, with the fare basis and
// class Travelport priced. Brand tiers come from the search, which the price
// reply does not repeat.
func pricedLeg(p dto.ProductID, searched itinerary.Leg) itinerary.Leg {
	var leg itinerary.Leg
	for i, fs := range p.FlightSegment {
		if fs.Flight == nil {
			return searched
		}
		fp := mapping.FlightProduct(p.PassengerFlight, fs.Sequence, "")
		s := mapping.Segment(mapping.FromFlightID(fs.Flight), fp, nil)
		s.Married = fs.BoundFlightsInd != nil && *fs.BoundFlightsInd
		if i < len(searched.Segments) {
			s.BrandTier = searched.Segments[i].BrandTier
			if s.AvailabilitySource == "" {
				s.AvailabilitySource = searched.Segments[i].AvailabilitySource
			}
		}
		leg.Segments = append(leg.Segments, s)
	}
	if len(leg.Segments) == 0 {
		return searched
	}
	return leg
}

func validatingCarrier(v []dto.ValidatingAirline) string {
	for _, a := range v {
		if a.ValidatingAirline != "" {
			return a.ValidatingAirline
		}
	}
	return ""
}

// penaltiesOf reads the rules. A penalty amount without a currency is in the
// offer's currency, cur.
func penaltiesOf(ps []dto.Penalties, cur *dto.CurrencyCode) []Penalties {
	out := make([]Penalties, 0, len(ps))
	for _, p := range ps {
		set := Penalties{PassengerTypes: passengerTypes(p.PassengerTypeCodes)}
		for _, c := range p.Change {
			set.Change = append(set.Change, penalty(dto.Cancel(c), cur))
		}
		for _, c := range p.Cancel {
			set.Cancel = append(set.Cancel, penalty(c, cur))
		}
		out = append(out, set)
	}
	return out
}

// penalty reads one rule. Change and Cancel have identical fields, so both
// arrive here as a Cancel.
func penalty(c dto.Cancel, cur *dto.CurrencyCode) Penalty {
	p := Penalty{Permitted: !strings.Contains(c.Type, "NotPermitted") && !strings.EqualFold(c.NotPermittedInd, "true")}
	for _, w := range c.PenaltyTypes {
		p.When = append(p.When, string(w))
	}
	for _, a := range c.Penalty {
		if a.Amount != nil && p.Amount == nil {
			m := mapping.Amount(a.Amount.Value, cur)
			if a.Amount.Code != "" {
				m = mapping.Amount(a.Amount.Value, &dto.CurrencyCode{Value: a.Amount.Code, DecimalPlace: a.Amount.MinorUnit})
			}
			p.Amount = &m
		}
		if a.Percent > p.Percent {
			p.Percent = a.Percent
		}
	}
	return p
}

func baggageOf(bs []dto.BaggageAllowance) []Baggage {
	out := make([]Baggage, 0, len(bs))
	for _, b := range bs {
		bag := Baggage{
			PassengerTypes: passengerTypes(b.PassengerTypeCodes),
			Kind:           string(b.BaggageType),
			Segments:       b.SegmentSequenceList,
		}
		if len(b.Text) > 0 {
			bag.Allowance = strings.TrimSpace(b.Text[0])
		}
		for _, item := range b.BaggageItem {
			if item.Text != "" {
				bag.Description = item.Text
				break
			}
		}
		out = append(out, bag)
	}
	return out
}

func passengerTypes(codes []string) []itinerary.PassengerType {
	if len(codes) == 0 {
		return nil
	}
	out := make([]itinerary.PassengerType, 0, len(codes))
	for _, c := range codes {
		out = append(out, itinerary.PassengerType(strings.ToUpper(c)))
	}
	return out
}
