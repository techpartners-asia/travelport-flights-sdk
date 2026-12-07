package flights

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Endpoint wrappers, one per request in the DevKit collection, grouped in workflow order:
// Search → Price → Reservation Workbench → Commit → Ticket → Changes/Exchange.
// Pass optional headers/query modifiers (e.g. WithHeader("taxBreakDown","true")) via opts.

const (
	catalogSearch = "/air/catalog/search/catalogproductofferings"
	workbench     = "/reservationworkbench/"
	reservations  = "/air/book/reservation/reservations"
	tickets       = "/air/ticket/tickets/"
	queue         = "/air/queue/queue"

	svcTraveler = "air/book/traveler"
	svcAirOffer = "air/book/airoffer"
	svcPayment  = "air/payment"
)

// wb builds "/<service>/reservationworkbench/<id><suffix>".
func wb(service, id, suffix string) string {
	return "/" + service + workbench + url.PathEscape(id) + suffix
}

// decode unmarshals a successful response into T. An empty body (e.g. 204) yields a zero T.
func decode[T any](raw json.RawMessage, err error) (*T, error) {
	if err != nil {
		return nil, err
	}
	v := new(T)
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return nil, fmt.Errorf("travelport: decode %T: %w", v, err)
	}
	return v, nil
}

func (c *Client) post(ctx context.Context, path string, body any, opts []Option) (json.RawMessage, error) {
	return c.Do(ctx, http.MethodPost, path, body, opts...)
}

func (c *Client) get(ctx context.Context, path string, opts []Option) (json.RawMessage, error) {
	return c.Do(ctx, http.MethodGet, path, nil, opts...)
}

func (c *Client) del(ctx context.Context, path string, opts []Option) (json.RawMessage, error) {
	return c.Do(ctx, http.MethodDelete, path, nil, opts...)
}

func (c *Client) put(ctx context.Context, path string, body any, opts []Option) (json.RawMessage, error) {
	return c.Do(ctx, http.MethodPut, path, body, opts...)
}

// AncillaryOfferResponse is what AddAncillaryOffer returns: the spec says OfferListResponse,
// but the DevKit shows the API also answering with CatalogOfferingsAncillaryListResponse.
type AncillaryOfferResponse struct {
	OfferListResponseWrapper
	CatalogOfferingsAncillaryListResponse *CatalogOfferingsAncillaryListResponse `json:"CatalogOfferingsAncillaryListResponse,omitempty"`
}

// DivideResponse is what DivideReservation returns. The spec's ReservationListResponseWrapper
// names the wrong key; the API (per the DevKit) answers {"ReservationListResponse":{"Reservation":[...]}}.
type DivideResponse struct {
	ReservationListResponse *ReservationListResponse `json:"ReservationListResponse,omitempty"`
}

// ReservationListResponse holds the reservations produced by an order divide.
type ReservationListResponse struct {
	Type        string        `json:"@type,omitempty"`
	Reservation []Reservation `json:"Reservation,omitempty"`
}

// ---- 1. Search ----

// Search runs a CatalogProductOfferingsQueryRequest (one-way, round-trip, multi-city, modifiers).
func (c *Client) Search(ctx context.Context, body *CatalogProductOfferingsQueryRequest, opts ...Option) (*CatalogProductOfferingsResponseWrapper, error) {
	return decode[CatalogProductOfferingsResponseWrapper](c.post(ctx, catalogSearch, body, opts))
}

// SearchNextLeg requests the next leg of a round-trip (buildnext).
func (c *Client) SearchNextLeg(ctx context.Context, body *CatalogProductOfferingsQueryBuildNext, opts ...Option) (*CatalogProductOfferingsResponseWrapper, error) {
	return decode[CatalogProductOfferingsResponseWrapper](c.post(ctx, catalogSearch+"/buildnext", body, opts))
}

// SearchOptions runs a Flight Specific Led Search (buildoptions).
func (c *Client) SearchOptions(ctx context.Context, body *CatalogProductOfferingsQueryBuildOptions, opts ...Option) (*CatalogProductOfferingsResponseWrapper, error) {
	return decode[CatalogProductOfferingsResponseWrapper](c.post(ctx, catalogSearch+"/buildoptions", body, opts))
}

// SeatMap returns seat availability (pre- or post-booking).
func (c *Client) SeatMap(ctx context.Context, body *CatalogOfferingsQuerySeatAvailability, opts ...Option) (*CatalogOfferingsAncillaryListResponseWrapper, error) {
	return decode[CatalogOfferingsAncillaryListResponseWrapper](c.post(ctx, "/air/search/seat/catalogofferingsancillaries/seatavailabilities", body, opts))
}

// ---- 2. Price ----

// Price prices selected products (OfferQueryBuildFromProducts).
func (c *Client) Price(ctx context.Context, body *OfferQueryBuildFromProducts, opts ...Option) (*OfferListResponseWrapper, error) {
	return decode[OfferListResponseWrapper](c.post(ctx, "/air/price/offers/buildfromproducts", body, opts))
}

// FareRulesFromOffer gets fare rules for a priced offer. fareRuleType is e.g. "ShortText".
func (c *Client) FareRulesFromOffer(ctx context.Context, offerID, fareRuleType string, opts ...Option) (*FareRuleListResponseWrapper, error) {
	opts = append(opts, WithQuery("offerIdentifier", offerID), WithQuery("fareRuleType", fareRuleType))
	return decode[FareRuleListResponseWrapper](c.get(ctx, "/air/farerule/farerules/fromoffer", opts))
}

// ---- 3. Reservation workbench ----

// CreateWorkbench starts a new booking session; the response holds the workbench id.
func (c *Client) CreateWorkbench(ctx context.Context, body *ReservationID, opts ...Option) (*ReservationResponseWrapper, error) {
	return decode[ReservationResponseWrapper](c.post(ctx, "/air/book/session/reservationworkbench", body, opts))
}

// CreateWorkbenchFromLocator opens a workbench on an existing PNR (post-commit changes).
func (c *Client) CreateWorkbenchFromLocator(ctx context.Context, locator string, opts ...Option) (*ReservationResponseWrapper, error) {
	opts = append(opts, WithQuery("Locator", locator))
	return decode[ReservationResponseWrapper](c.post(ctx, "/air/book/session/reservationworkbench/buildfromlocator", nil, opts))
}

// CreateWorkbenchFromTicket opens a workbench from a ticket number.
func (c *Client) CreateWorkbenchFromTicket(ctx context.Context, ticketNumber string, opts ...Option) (*ReservationResponseWrapper, error) {
	return decode[ReservationResponseWrapper](c.post(ctx, "/air/book/session/reservationworkbench/buildfromidentifier/"+url.PathEscape(ticketNumber), nil, opts))
}

// GetWorkbench retrieves the current workbench state.
func (c *Client) GetWorkbench(ctx context.Context, workbenchID string, opts ...Option) (*ReservationResponseWrapper, error) {
	return decode[ReservationResponseWrapper](c.get(ctx, wb("air/book/session", workbenchID, ""), opts))
}

// IgnoreWorkbench discards an uncommitted workbench.
func (c *Client) IgnoreWorkbench(ctx context.Context, workbenchID string, opts ...Option) (json.RawMessage, error) {
	return c.del(ctx, wb("air/book/session", workbenchID, ""), opts)
}

// AddTraveler adds one traveler.
func (c *Client) AddTraveler(ctx context.Context, workbenchID string, body *Traveler, opts ...Option) (*TravelerResponseWrapper, error) {
	return decode[TravelerResponseWrapper](c.post(ctx, wb(svcTraveler, workbenchID, "/travelers"), body, opts))
}

// AddTravelers adds several travelers in one call.
func (c *Client) AddTravelers(ctx context.Context, workbenchID string, body *TravelerListRequest, opts ...Option) (*TravelerListResponseWrapper, error) {
	return decode[TravelerListResponseWrapper](c.post(ctx, wb(svcTraveler, workbenchID, "/travelers/list"), body, opts))
}

// BuildTravelerUpdatableItems returns the updatable items for a traveler (modify flow).
func (c *Client) BuildTravelerUpdatableItems(ctx context.Context, workbenchID string, body *TravelerUpdatableItemsQueryBuildFromTraveler, opts ...Option) (*TravelerUpdatableItemsListResponseWrapper, error) {
	return decode[TravelerUpdatableItemsListResponseWrapper](c.post(ctx, wb("air/book/updatableItem", workbenchID, "/travelerupdatableitems/buildfromtraveler"), body, opts))
}

// UpdateTraveler applies updated items to a traveler.
func (c *Client) UpdateTraveler(ctx context.Context, workbenchID, travelerID string, body *TravelerQueryUpdate, opts ...Option) (json.RawMessage, error) {
	return c.put(ctx, wb(svcTraveler, workbenchID, "/travelers/updatefromtravelerupdateditems/"+url.PathEscape(travelerID)), body, opts)
}

// AddTravelAgency adds travel agency info.
func (c *Client) AddTravelAgency(ctx context.Context, workbenchID string, body *TravelAgencyQueryTravelAgencyWrapper, opts ...Option) (*TravelAgencyResponse, error) {
	return decode[TravelAgencyResponse](c.post(ctx, wb("air/ticket/travelagency", workbenchID, "/travelagency"), body, opts))
}

// AddOffer adds the priced air offer to the workbench.
func (c *Client) AddOffer(ctx context.Context, workbenchID string, body *OfferQueryBuildFromProducts, opts ...Option) (*OfferListResponseWrapper, error) {
	return decode[OfferListResponseWrapper](c.post(ctx, wb(svcAirOffer, workbenchID, "/offers/buildfromproducts"), body, opts))
}

// AddAncillaryOffer adds a seat/bag ancillary offer.
func (c *Client) AddAncillaryOffer(ctx context.Context, workbenchID string, body *OfferQueryBuildAncillaryOffersFromCatalogOfferings, opts ...Option) (*AncillaryOfferResponse, error) {
	return decode[AncillaryOfferResponse](c.post(ctx, wb(svcAirOffer, workbenchID, "/offers/buildancillaryoffersfromcatalogofferings"), body, opts))
}

// CancelOffer cancels a seat or bag offer.
func (c *Client) CancelOffer(ctx context.Context, workbenchID string, body *OfferQueryCancelOffer, opts ...Option) (*OfferListResponseWrapper, error) {
	return decode[OfferListResponseWrapper](c.post(ctx, wb(svcAirOffer, workbenchID, "/offers/canceloffer"), body, opts))
}

// AddExchangeOffer adds the new offer chosen in an exchange search.
func (c *Client) AddExchangeOffer(ctx context.Context, workbenchID string, body *OfferQueryBuildFromCatalogOfferings, opts ...Option) (*ExchangeOfferListResponseWrapper, error) {
	return decode[ExchangeOfferListResponseWrapper](c.post(ctx, wb("air/book/offer", workbenchID, "/offers/buildfromcatalogofferings"), body, opts))
}

// AddSpecialServices adds SSRs (meals, wheelchair, etc.).
func (c *Client) AddSpecialServices(ctx context.Context, workbenchID string, body *SpecialServiceListRequest, opts ...Option) (*SpecialServiceListResponseWrapper, error) {
	return decode[SpecialServiceListResponseWrapper](c.post(ctx, wb("air/book/specialservices", workbenchID, "/specialservices/list"), body, opts))
}

// DeleteSpecialService removes one SSR.
func (c *Client) DeleteSpecialService(ctx context.Context, workbenchID, serviceID string, opts ...Option) (json.RawMessage, error) {
	return c.del(ctx, wb("air/book/specialservices", workbenchID, "/specialservices/"+url.PathEscape(serviceID)), opts)
}

// AddAccounting adds accounting remarks.
func (c *Client) AddAccounting(ctx context.Context, workbenchID string, body *Accounting, opts ...Option) (*AccountingResponseWrapper, error) {
	return decode[AccountingResponseWrapper](c.post(ctx, wb("air/book/accounting", workbenchID, "/accountings"), body, opts))
}

// DeleteAccounting removes accounting name/value pairs.
func (c *Client) DeleteAccounting(ctx context.Context, workbenchID, accountingID string, pairIDs []string, opts ...Option) (json.RawMessage, error) {
	opts = append(opts, WithQuery("NameValuePairIds", strings.Join(pairIDs, ",")))
	return c.del(ctx, wb("air/book/accounting", workbenchID, "/accountings/"+url.PathEscape(accountingID)+"/namevaluepairs"), opts)
}

// AddDocumentOverrides adds commission/fare document overrides.
func (c *Client) AddDocumentOverrides(ctx context.Context, workbenchID string, body *DocumentOverrides, opts ...Option) (*DocumentOverridesResponseWrapper, error) {
	return decode[DocumentOverridesResponseWrapper](c.post(ctx, "/air/book/documentoverride/Reservation/"+url.PathEscape(workbenchID)+"/documentoverrides", body, opts))
}

// AddRemarks adds reservation comments (general/itinerary remarks).
func (c *Client) AddRemarks(ctx context.Context, workbenchID string, body *ReservationCommentListRequest, opts ...Option) (*ReservationCommentListResponseWrapper, error) {
	return decode[ReservationCommentListResponseWrapper](c.post(ctx, wb("air/book/remarks", workbenchID, "/reservationcomments/list"), body, opts))
}

// DeleteRemarks removes comments from a reservation comment group.
func (c *Client) DeleteRemarks(ctx context.Context, workbenchID, reservationCommentID string, commentIDs []string, opts ...Option) (json.RawMessage, error) {
	opts = append(opts, WithQuery("CommentIds", strings.Join(commentIDs, ",")))
	return c.del(ctx, wb("air/book/remarks", workbenchID, "/reservationcomments/"+url.PathEscape(reservationCommentID)+"/comments"), opts)
}

// AddPrimaryContact adds CTCE/CTCM primary contacts.
func (c *Client) AddPrimaryContact(ctx context.Context, workbenchID string, body *PrimaryContact, opts ...Option) (*PrimaryContactResponseWrapper, error) {
	return decode[PrimaryContactResponseWrapper](c.post(ctx, wb("air/book/primarycontact", workbenchID, "/primarycontacts"), body, opts))
}

// DeletePrimaryContact removes a primary contact.
func (c *Client) DeletePrimaryContact(ctx context.Context, workbenchID, contactID string, opts ...Option) (json.RawMessage, error) {
	return c.del(ctx, wb("air/book/primarycontact", workbenchID, "/primarycontacts/"+url.PathEscape(contactID)), opts)
}

// AddFormOfPayment adds a form of payment (cash, card, ...).
func (c *Client) AddFormOfPayment(ctx context.Context, workbenchID string, body *FormOfPaymentID, opts ...Option) (*FormOfPaymentResponseWrapper, error) {
	return decode[FormOfPaymentResponseWrapper](c.post(ctx, wb(svcPayment, workbenchID, "/formofpayment"), body, opts))
}

// UpdateFormOfPayment replaces a form of payment.
func (c *Client) UpdateFormOfPayment(ctx context.Context, workbenchID, fopID string, body *FormOfPaymentID, opts ...Option) (*FormOfPaymentResponseWrapper, error) {
	return decode[FormOfPaymentResponseWrapper](c.put(ctx, wb(svcPayment, workbenchID, "/formofpayment/"+url.PathEscape(fopID)), body, opts))
}

// DeleteFormOfPayment removes a form of payment.
func (c *Client) DeleteFormOfPayment(ctx context.Context, workbenchID, fopID string, opts ...Option) (json.RawMessage, error) {
	return c.del(ctx, wb(svcPayment, workbenchID, "/formofpayment/"+url.PathEscape(fopID)), opts)
}

// AddPayment applies payment to the offer, which triggers ticketing on commit.
func (c *Client) AddPayment(ctx context.Context, workbenchID string, body *Payment, opts ...Option) (*PaymentResponseWrapper, error) {
	return decode[PaymentResponseWrapper](c.post(ctx, wb("air/paymentoffer", workbenchID, "/payments"), body, opts))
}

// CancelItems cancels air offers in the workbench.
func (c *Client) CancelItems(ctx context.Context, workbenchID string, body *CancelRequest, opts ...Option) (*ReservationResponseWrapper, error) {
	return decode[ReservationResponseWrapper](c.post(ctx, wb("book", workbenchID, "/reservations/cancelitems"), body, opts))
}

// Commit commits the workbench (hold, ticket, change). Pass modifiers such as queue placement via opts/body.
func (c *Client) Commit(ctx context.Context, workbenchID string, body *ReservationQueryCommitReservation, opts ...Option) (*ReservationResponseWrapper, error) {
	return decode[ReservationResponseWrapper](c.post(ctx, reservations+"/"+url.PathEscape(workbenchID), body, opts))
}

// ---- 4. Reservation ----

// GetReservation retrieves a booking by PNR locator.
func (c *Client) GetReservation(ctx context.Context, locator string, opts ...Option) (*ReservationResponseWrapper, error) {
	return decode[ReservationResponseWrapper](c.get(ctx, reservations+"/"+url.PathEscape(locator), opts))
}

// DivideReservation splits travelers into a new PNR.
func (c *Client) DivideReservation(ctx context.Context, body *ReservationQueryDivide, opts ...Option) (*DivideResponse, error) {
	return decode[DivideResponse](c.post(ctx, reservations+"/divide", body, opts))
}

// FareRulesFromReservation gets fare rules for a booked PNR.
func (c *Client) FareRulesFromReservation(ctx context.Context, locator, fareRuleType string, opts ...Option) (*FareRuleListResponseWrapper, error) {
	opts = append(opts, WithQuery("reservationIdentifier", locator), WithQuery("fareRuleType", fareRuleType))
	return decode[FareRuleListResponseWrapper](c.get(ctx, "/air/farerule/farerules/fromreservation", opts))
}

// ShopAncillaries shops ancillaries (bags, etc.) for a booking.
func (c *Client) ShopAncillaries(ctx context.Context, body *CatalogOfferingsQueryAncillaries, opts ...Option) (*CatalogOfferingsAncillaryListResponseWrapper, error) {
	return decode[CatalogOfferingsAncillaryListResponseWrapper](c.post(ctx, "/air/ancillaryshop/catalogofferingsancillaries", body, opts))
}

// ---- 5. Exchange ----

// TicketChangeEligibility checks exchange eligibility; pass WithQuery("Locator", pnr) or WithQuery("Ticket", number).
func (c *Client) TicketChangeEligibility(ctx context.Context, opts ...Option) (*TicketChangeEligibilityListResponseWrapper, error) {
	return decode[TicketChangeEligibilityListResponseWrapper](c.get(ctx, "/eligibility/ticketchangeeligibilities", opts))
}

// ExchangeSearch searches for new flights for an exchange.
func (c *Client) ExchangeSearch(ctx context.Context, body *CatalogOfferingsQueryAirChange, opts ...Option) (*CatalogOfferingsAirChangeResponseWrapper, error) {
	return decode[CatalogOfferingsAirChangeResponseWrapper](c.post(ctx, "/exchangesearch/catalogofferingsairchange", body, opts))
}

// ---- 6. Tickets, documents, queues ----

// GetTicket displays a ticket.
func (c *Client) GetTicket(ctx context.Context, ticketNumber string, opts ...Option) (*TicketListResponseWrapper, error) {
	return decode[TicketListResponseWrapper](c.get(ctx, tickets+url.PathEscape(ticketNumber), opts))
}

// UpdateTicketStatus changes a ticket's status (e.g. void).
func (c *Client) UpdateTicketStatus(ctx context.Context, ticketNumber string, body *TicketQueryUpdateTicket, opts ...Option) (*TicketIDResponseWrapper, error) {
	return decode[TicketIDResponseWrapper](c.put(ctx, tickets+"updatestatus/"+url.PathEscape(ticketNumber), body, opts))
}

// GetReceipts lists ticket receipts (ticket index) for a PNR.
func (c *Client) GetReceipts(ctx context.Context, locator string, opts ...Option) (*ReceiptListResponseWrapper, error) {
	return decode[ReceiptListResponseWrapper](c.get(ctx, "/air/receipt/reservations/"+url.PathEscape(locator)+"/receipts", opts))
}

// GetDocumentList lists documents for a PNR.
func (c *Client) GetDocumentList(ctx context.Context, locator string, opts ...Option) (*DocumentHistoryListResponseWrapper, error) {
	return decode[DocumentHistoryListResponseWrapper](c.get(ctx, "/documents/documentlist/"+url.PathEscape(locator), opts))
}

// DocumentHistory returns document history.
func (c *Client) DocumentHistory(ctx context.Context, body *DocumentHistoryQueryRequest, opts ...Option) (*DocumentHistoryResponseWrapper, error) {
	return decode[DocumentHistoryResponseWrapper](c.post(ctx, "/documents/history", body, opts))
}

// QueueList lists a queue.
func (c *Client) QueueList(ctx context.Context, body *AgencyQueueSummary, opts ...Option) (*AgencyQueueResponseWrapper, error) {
	return decode[AgencyQueueResponseWrapper](c.post(ctx, queue+"/list", body, opts))
}

// QueuePlace places a PNR on a queue.
func (c *Client) QueuePlace(ctx context.Context, body *AgencyQueueSummary, opts ...Option) (*BaseResponseWrapper, error) {
	return decode[BaseResponseWrapper](c.post(ctx, queue, body, opts))
}

// QueueRemove removes a PNR from a queue.
func (c *Client) QueueRemove(ctx context.Context, body *AgencyQueueSummary, opts ...Option) (*BaseResponseWrapper, error) {
	return decode[BaseResponseWrapper](c.post(ctx, queue+"/remove", body, opts))
}
