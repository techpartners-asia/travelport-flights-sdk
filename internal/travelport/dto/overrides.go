// Package dto holds Travelport's wire shapes: the structs generated from the
// Flights OpenAPI spec (types_gen.go) plus the few places the spec is wrong.
//
// It is internal so callers cannot depend on it. Only each context's mapper
// sees these types; the public API speaks in domain types.
package dto

//go:generate python3 -I ../../../tools/gentypes.py ../../../openapi/air-v11.37.3.json types_gen.go
//go:generate gofmt -w types_gen.go

// AncillaryOfferResponse is what adding an ancillary offer returns: the spec
// says OfferListResponse, but the DevKit shows the API also answering with
// CatalogOfferingsAncillaryListResponse.
type AncillaryOfferResponse struct {
	OfferListResponseWrapper
	CatalogOfferingsAncillaryListResponse *CatalogOfferingsAncillaryListResponse `json:"CatalogOfferingsAncillaryListResponse,omitempty"`
}

// DivideResponse is what an order divide returns. The spec's
// ReservationListResponseWrapper names the wrong key; the API (per the DevKit)
// answers {"ReservationListResponse":{"Reservation":[...]}}.
type DivideResponse struct {
	ReservationListResponse *ReservationListResponse `json:"ReservationListResponse,omitempty"`
}

// ReservationListResponse holds the reservations produced by an order divide.
type ReservationListResponse struct {
	Type        string        `json:"@type,omitempty"`
	Reservation []Reservation `json:"Reservation,omitempty"`
}
