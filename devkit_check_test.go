package flights

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

type pmItem struct {
	Name    string   `json:"name"`
	Item    []pmItem `json:"item"`
	Request *struct {
		Method string `json:"method"`
		URL    struct {
			Raw string `json:"raw"`
		} `json:"url"`
		Body struct {
			Raw string `json:"raw"`
		} `json:"body"`
	} `json:"request"`
	Response []struct {
		Code int    `json:"code"`
		Body string `json:"body"`
	} `json:"response"`
}

var kitTypes = []struct {
	method, re string
	req, resp  any
}{
	{"POST", `/air/catalog/search/catalogproductofferings$`, CatalogProductOfferingsQueryRequest{}, CatalogProductOfferingsResponseWrapper{}},
	{"POST", `/buildnext$`, CatalogProductOfferingsQueryBuildNext{}, CatalogProductOfferingsResponseWrapper{}},
	{"POST", `/buildoptions$`, CatalogProductOfferingsQueryBuildOptions{}, CatalogProductOfferingsResponseWrapper{}},
	{"POST", `/seatavailabilities$`, CatalogOfferingsQuerySeatAvailability{}, CatalogOfferingsAncillaryListResponseWrapper{}},
	{"POST", `/air/price/offers/buildfromproducts$`, OfferQueryBuildFromProducts{}, OfferListResponseWrapper{}},
	{"POST", `/air/book/session/reservationworkbench$`, ReservationID{}, ReservationResponseWrapper{}},
	{"GET", `/air/book/session/reservationworkbench/[^/]+$`, nil, ReservationResponseWrapper{}},
	{"POST", `/travelers$`, Traveler{}, TravelerResponseWrapper{}},
	{"POST", `/travelers/list$`, TravelerListRequest{}, TravelerListResponseWrapper{}},
	{"POST", `/offers/buildfromproducts$`, OfferQueryBuildFromProducts{}, OfferListResponseWrapper{}},
	{"POST", `/buildancillaryoffersfromcatalogofferings$`, OfferQueryBuildAncillaryOffersFromCatalogOfferings{}, AncillaryOfferResponse{}},
	{"POST", `/specialservices/list$`, SpecialServiceListRequest{}, SpecialServiceListResponseWrapper{}},
	{"POST", `/accountings$`, Accounting{}, AccountingResponseWrapper{}},
	{"POST", `/documentoverrides$`, DocumentOverrides{}, DocumentOverridesResponseWrapper{}},
	{"POST", `/reservationcomments/list$`, ReservationCommentListRequest{}, ReservationCommentListResponseWrapper{}},
	{"POST", `/primarycontacts$`, PrimaryContact{}, PrimaryContactResponseWrapper{}},
	{"POST", `/formofpayment$`, FormOfPaymentID{}, FormOfPaymentResponseWrapper{}},
	{"POST", `/payments$`, Payment{}, PaymentResponseWrapper{}},
	{"POST", `/reservations/divide$`, ReservationQueryDivide{}, DivideResponse{}},
	{"POST", `/air/book/reservation/reservations/[^/]+$`, ReservationQueryCommitReservation{}, ReservationResponseWrapper{}},
	{"GET", `/air/book/reservation/reservations/[^/]+$`, nil, ReservationResponseWrapper{}},
	{"POST", `/catalogofferingsairchange$`, CatalogOfferingsQueryAirChange{}, CatalogOfferingsAirChangeResponseWrapper{}},
	{"POST", `/offers/buildfromcatalogofferings$`, OfferQueryBuildFromCatalogOfferings{}, ExchangeOfferListResponseWrapper{}},
	{"POST", `/air/queue/queue$`, AgencyQueueSummary{}, BaseResponseWrapper{}},
	{"GET", `/air/ticket/tickets/[^/]+$`, nil, TicketListResponseWrapper{}},
	{"GET", `/ticketchangeeligibilities$`, nil, TicketChangeEligibilityListResponseWrapper{}},
	{"POST", `/catalogofferingsancillaries$`, CatalogOfferingsQueryAncillaries{}, CatalogOfferingsAncillaryListResponseWrapper{}},
}

var (
	placeholder       = regexp.MustCompile(`\{\{[^}]*\}\}`)
	quotedPlaceholder = regexp.MustCompile(`"\{\{[^}]*\}\}"`)
)

// unwrap strips the {"TypeName": {...}} envelope some DevKit requests use; the spec documents the bare object.
func unwrap(body []byte) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil || len(m) != 1 {
		return body
	}
	for k, v := range m {
		if k != "" && k[0] >= 'A' && k[0] <= 'Z' && len(v) > 0 && v[0] == '{' {
			return v
		}
	}
	return body
}

// strictDecode decodes body into a new value of proto's type, rejecting unknown fields.
// It returns "ok", "unknownfield" (decodes, but the spec lacks a field), "skipped"
// (placeholders we cannot fill) or "fail" (type mismatch: the call would error).
func strictDecode(t *testing.T, where, body string, proto any, isReq bool) string {
	body = strings.TrimSpace(quotedPlaceholder.ReplaceAllString(body, `"x"`))
	if body == "" || placeholder.MatchString(body) || !json.Valid([]byte(body)) {
		return "skipped"
	}
	b := []byte(body)
	if isReq {
		b = unwrap(b)
	}
	v := reflect.New(reflect.TypeOf(proto)).Interface()
	if err := json.Unmarshal(b, v); err != nil {
		t.Logf("%s: %T: %v", where, v, err)
		return "fail"
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(reflect.New(reflect.TypeOf(proto)).Interface()); err != nil {
		t.Logf("spec gap (field dropped on decode) %s: %v", where, err)
		return "unknownfield"
	}
	return "ok"
}

func kitTypeFor(method, url string) (any, any, bool) {
	u := strings.SplitN(url, "?", 2)[0]
	for _, k := range kitTypes {
		if k.method == method && regexp.MustCompile(k.re).MatchString(u) {
			return k.req, k.resp, true
		}
	}
	return nil, nil, false
}

func checkItem(t *testing.T, it pmItem, stats map[string]int) {
	req, resp, ok := kitTypeFor(it.Request.Method, it.Request.URL.Raw)
	if !ok {
		return
	}
	if req != nil {
		stats["req_"+strictDecode(t, "REQ "+it.Name, it.Request.Body.Raw, req, true)]++
	}
	for _, r := range it.Response {
		if r.Code < 300 {
			stats["resp_"+strictDecode(t, "RESP "+it.Name, r.Body, resp, false)]++
		}
	}
}

func walkItems(t *testing.T, items []pmItem, stats map[string]int) {
	for _, it := range items {
		walkItems(t, it.Item, stats)
		if it.Request != nil {
			checkItem(t, it, stats)
		}
	}
}

// TestDevKitPayloads decodes every DevKit example into the generated types. Every response must
// decode without type errors; unknown fields and request mismatches are only logged, because the
// DevKit is looser than the spec (strings for numbers, single objects for arrays, extra fields).
func TestDevKitPayloads(t *testing.T) {
	path := os.Getenv("TP_DEVKIT")
	if path == "" {
		t.Skip("set TP_DEVKIT to the DevKit Postman collection")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root pmItem
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	stats := map[string]int{}
	walkItems(t, root.Item, stats)
	t.Logf("stats: %v", stats)
	if stats["resp_fail"] > 0 || stats["resp_ok"] == 0 {
		t.Fail()
	}
}
