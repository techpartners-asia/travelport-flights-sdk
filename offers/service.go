// Package offers finds and prices flights: what a journey costs, and which
// fares are bookable.
package offers

import (
	"context"

	"github.com/techpartners-asia/travelport-flights-sdk/internal/mapping"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport/dto"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
)

// Service searches and prices flights. Obtain one from the SDK client:
//
//	client, _ := sdk.New(cfg)
//	found, err := client.Offers.Search(ctx, offers.SearchQuery{...})
//
// It is an interface so callers can substitute a fake in their own tests.
type Service interface {
	// Search returns priced journeys for the query, cheapest-first as
	// Travelport orders them. No availability is an empty slice, not an error.
	Search(ctx context.Context, query SearchQuery) ([]Offer, error)
	// Price re-prices an offer against live inventory and returns its fare
	// rules. A fare that has gone since the search is an *apierr.APIError
	// matching apierr.ErrRejected.
	Price(ctx context.Context, offer Offer) (*PricedOffer, error)
}

type service struct {
	client *travelport.Client
}

// NewService returns the offers service backed by client.
func NewService(client *travelport.Client) Service {
	return &service{client: client}
}

func (s *service) Search(ctx context.Context, query SearchQuery) ([]Offer, error) {
	if err := query.validate(); err != nil {
		return nil, err
	}
	resp, err := travelport.Do[dto.CatalogProductOfferingsResponseWrapper](ctx, s.client, travelport.Request{
		Op:   "search",
		Path: "/air/catalog/search/catalogproductofferings",
		Body: query.wire(),
	})
	if err != nil {
		return nil, err
	}
	who := itinerary.Itinerary{Passengers: query.Passengers, ChildAges: query.ChildAges}
	return mapSearch(resp.CatalogProductOfferingsResponse, len(query.Routes), who, query.maxOffers()), nil
}

func (s *service) Price(ctx context.Context, offer Offer) (*PricedOffer, error) {
	if err := offer.Itinerary.Validate(); err != nil {
		return nil, err
	}
	resp, err := travelport.Do[dto.OfferListResponseWrapper](ctx, s.client, travelport.Request{
		Op:   "price",
		Path: "/air/price/offers/buildfromproducts",
		Body: mapping.ProductsQuery(offer.Itinerary),
	})
	if err != nil {
		return nil, err
	}
	if resp.OfferListResponse == nil || len(resp.OfferListResponse.OfferID) == 0 {
		return nil, travelport.Rejected(resp, "no priced offer returned")
	}
	priced := mapPriced(resp.OfferListResponse.OfferID[0], offer)
	return &priced, nil
}
