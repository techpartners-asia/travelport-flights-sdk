package offers

import (
	"regexp"
	"time"

	"github.com/techpartners-asia/travelport-flights-sdk/apierr"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/mapping"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport/dto"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
)

// DefaultMaxOffers caps a search when SearchQuery.MaxOffers is zero. A round
// trip is the cartesian product of its legs' options, so it grows fast.
const DefaultMaxOffers = 250

const routesField = "Routes"

var airportCode = regexp.MustCompile(`^[A-Z]{3}$`)

// Route is one leg to search: from where, to where, on which day.
type Route struct {
	// From and To are IATA airport or city codes, e.g. "SYD", "LON".
	From, To string
	// Date is the departure day; only its year, month and day are sent.
	Date time.Time
}

// SearchQuery is a flight search.
type SearchQuery struct {
	// Routes are the legs in travel order: one for one-way, two for a round
	// trip, more for multi-city. Every offer prices all of them together.
	Routes     []Route
	Passengers itinerary.Passengers
	// ChildAges are the children's ages when travel starts, one per child.
	// Empty searches every child at itinerary.DefaultChildAge.
	ChildAges []int
	// Cabin restricts the search to one cabin. Empty searches all.
	Cabin itinerary.Cabin
	// ExcludeCarriers are airlines never to offer, as IATA codes.
	ExcludeCarriers []string
	// MaxOffers caps the result. Zero means DefaultMaxOffers.
	MaxOffers int
}

func (q SearchQuery) validate() error {
	var errs apierr.ValidationErrors
	if len(q.Routes) == 0 {
		errs = errs.Append(routesField, "needs at least one route")
	}
	for i, r := range q.Routes {
		if !airportCode.MatchString(r.From) || !airportCode.MatchString(r.To) {
			errs = append(errs, apierr.Invalidf(routesField, "route %d: From and To must be three-letter IATA codes, got %q and %q", i+1, r.From, r.To))
		}
		if r.Date.IsZero() {
			errs = append(errs, apierr.Invalidf(routesField, "route %d: Date is required", i+1))
		}
	}
	errs = append(errs, q.Passengers.Problems()...)
	errs = append(errs, q.Passengers.ChildAgeProblems(q.ChildAges)...)
	if !q.Cabin.IsValid() {
		errs = append(errs, apierr.Invalidf("Cabin", "%q is not a Travelport cabin", q.Cabin))
	}
	if q.MaxOffers < 0 {
		errs = errs.Append("MaxOffers", "must not be negative")
	}
	return errs.OrNil()
}

func (q SearchQuery) maxOffers() int {
	if q.MaxOffers == 0 {
		return DefaultMaxOffers
	}
	return q.MaxOffers
}

// wire builds the search. Journey representation makes every leg come back
// priced as part of a whole itinerary, joined by CombinabilityCode.
func (q SearchQuery) wire() *dto.CatalogProductOfferingsQueryRequest {
	air := &dto.CatalogProductOfferingsRequestAir{
		Type:                       "CatalogProductOfferingsRequestAir",
		MaxNumberOfUpsellsToReturn: 1,
		ContentSourceList:          []dto.ContentSourceEnum{"GDS"},
		PassengerCriteria:          mapping.PassengerCriteria(q.Passengers, q.ChildAges),
		CustomResponseModifiersAir: &dto.CustomResponseModifiersAir{
			Type:                 "CustomResponseModifiersAir",
			SearchRepresentation: "Journey",
		},
	}
	for _, r := range q.Routes {
		air.SearchCriteriaFlight = append(air.SearchCriteriaFlight, dto.SearchCriteriaFlight{
			Type:          "SearchCriteriaFlight",
			DepartureDate: r.Date.Format(mapping.DateLayout),
			From:          &dto.FromTo{Value: r.From},
			To:            &dto.FromTo{Value: r.To},
		})
	}
	mods := &dto.SearchModifiersAir{Type: "SearchModifiersAir"}
	if q.Cabin != "" {
		mods.CabinPreference = []dto.CabinPreference{{Type: "CabinPreference", PreferenceType: "Permitted", Cabins: []dto.CabinAirEnum{dto.CabinAirEnum(q.Cabin)}}}
	}
	if len(q.ExcludeCarriers) > 0 {
		mods.CarrierPreference = []dto.CarrierPreference{{Type: "CarrierPreference", PreferenceType: "Prohibited", Carriers: q.ExcludeCarriers}}
	}
	if mods.CabinPreference != nil || mods.CarrierPreference != nil {
		air.SearchModifiersAir = mods
	}
	return &dto.CatalogProductOfferingsQueryRequest{Type: "CatalogProductOfferingsQueryRequest", CatalogProductOfferingsRequest: air}
}
