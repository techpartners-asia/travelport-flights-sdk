"""Generate the SDK's Postman collection and environment (no secrets).

Usage: python3 -I tools/postman.py postman
"""
import json, sys, os

out = sys.argv[1]
os.makedirs(out, exist_ok=True)

def js(s): return [l for l in s.strip("\n").split("\n")]

def req(name, method, path, body=None, test="", pre="", query=None, desc=""):
    url = {"raw": "{{baseURL}}/{{version}}" + path, "host": ["{{baseURL}}"],
           "path": ["{{version}}"] + [p for p in path.split("?")[0].split("/") if p]}
    if query:
        url["raw"] += "?" + "&".join(f"{k}={v}" for k, v in query)
        url["query"] = [{"key": k, "value": v} for k, v in query]
    r = {"method": method, "header": [], "url": url, "description": desc}
    if body is not None:
        r["body"] = {"mode": "raw", "raw": body if isinstance(body, str) else json.dumps(body, indent=2),
                     "options": {"raw": {"language": "json"}}}
    ev = []
    if pre: ev.append({"listen": "prerequest", "script": {"type": "text/javascript", "exec": js(pre)}})
    if test: ev.append({"listen": "test", "script": {"type": "text/javascript", "exec": js(test)}})
    return {"name": name, "event": ev, "request": r}

OK = 'if (pm.response.code >= 300) console.log(pm.info.requestName, pm.response.code, pm.response.text().slice(0, 600));\npm.test("HTTP 2xx", () => pm.expect(pm.response.code).to.be.within(200, 299));\nlet body = {};\ntry { body = pm.response.json(); } catch (e) { console.log("not JSON:", e.message); }\n'

def no_errors(key):
    return f'''pm.test("no Travelport errors", () => {{
    const r = body.{key} && body.{key}.Result;
    pm.expect(r && r.Error ? r.Error.map(e => e.Message).join("; ") : "").to.equal("");
}});
// The checks above already failed: stop before reading fields that are not there.
if (pm.response.code >= 300 || !body.{key} || (body.{key}.Result && body.{key}.Result.Error)) return;
'''

# ---- collection-level: token + common headers ----
collection_pre = r'''
// Fetch (or reuse) the OAuth token, like the SDK's token manager.
const exp = Number(pm.collectionVariables.get("tokenExpires") || 0);
if (!pm.collectionVariables.get("accessToken") || Date.now() > exp) {
    pm.sendRequest({
        url: pm.environment.get("authURL"),
        method: "POST",
        header: { "Content-Type": "application/x-www-form-urlencoded" },
        body: { mode: "urlencoded", urlencoded: [
            { key: "grant_type", value: "password" },
            { key: "username", value: pm.environment.get("username") },
            { key: "password", value: pm.environment.get("password") },
            { key: "client_id", value: pm.environment.get("clientId") },
            { key: "client_secret", value: pm.environment.get("clientSecret") },
        ]},
    }, (err, res) => {
        if (err || res.code !== 200) { console.error("token failed", err || res.code); return; }
        const t = res.json();
        pm.collectionVariables.set("accessToken", t.access_token);
        pm.collectionVariables.set("tokenExpires", Date.now() + (t.expires_in - 60) * 1000);
    });
}
pm.request.headers.upsert({ key: "Authorization", value: "Bearer {{accessToken}}" });
if (pm.environment.get("accessGroup")) {
    pm.request.headers.upsert({ key: "XAUTH_TRAVELPORT_ACCESSGROUP", value: "{{accessGroup}}" });
} else if (pm.environment.get("pcc")) {
    pm.request.headers.upsert({ key: "TVP-PCC-CORE", value: "{{pcc}}" });
}
pm.request.headers.upsert({ key: "Content-Version", value: "{{version}}" });
pm.request.headers.upsert({ key: "Accept-Version", value: "{{version}}" });
pm.request.headers.upsert({ key: "Content-Type", value: "application/json" });
pm.request.headers.upsert({ key: "Accept", value: "application/json" });
'''

def guard(flag):
    return f'''if (pm.environment.get("{flag}") !== "true") {{
    console.log("skipped: set {flag}=true to run");
    pm.execution.skipRequest();
}}
'''

# ---- 1 offers ----
search_pre = r'''
const d = new Date(Date.now() + Number(pm.environment.get("daysAhead") || 30) * 864e5);
pm.collectionVariables.set("departureDate", d.toISOString().slice(0, 10));
'''
search_body = {
    "@type": "CatalogProductOfferingsQueryRequest",
    "CatalogProductOfferingsRequest": {
        "@type": "CatalogProductOfferingsRequestAir",
        "maxNumberOfUpsellsToReturn": 1,
        "contentSourceList": ["GDS"],
        "PassengerCriteria": [{"@type": "PassengerCriteria", "number": 1, "passengerTypeCode": "ADT"}],
        "SearchCriteriaFlight": [{"@type": "SearchCriteriaFlight", "departureDate": "{{departureDate}}",
                                  "From": {"value": "{{origin}}"}, "To": {"value": "{{destination}}"}}],
        "CustomResponseModifiersAir": {"@type": "CustomResponseModifiersAir", "SearchRepresentation": "Journey"},
    },
}
search_test = OK + no_errors("CatalogProductOfferingsResponse") + r'''
// Same mapping as offers.Search + internal/mapping.ProductsQuery: pin the
// first offer's flights and booking classes into a price request.
const resp = body.CatalogProductOfferingsResponse;
const offerings = (resp.CatalogProductOfferings || {}).CatalogProductOffering || [];
pm.test("offers returned", () => pm.expect(offerings.length).to.be.above(0));
if (!offerings.length) return;
const offering = offerings[0];
const pbo = offering.ProductBrandOptions[0].ProductBrandOffering[0];
const list = t => (resp.ReferenceList.find(l => l["@type"] === t) || {});
const product = list("ReferenceListProduct").Product.find(p => p.id === pbo.Product[0].productRef);
const flights = list("ReferenceListFlight").Flight;
const brands = list("ReferenceListBrand").Brand || [];
const pf = product.PassengerFlight[0];
const criteria = product.FlightSegment.map(fs => {
    const f = flights.find(x => x.id === fs.Flight.FlightRef);
    const fp = pf.FlightProduct.find(p => p.segmentSequence.includes(fs.sequence));
    const brand = fp.Brand && brands.find(b => b.id === fp.Brand.BrandRef);
    const c = {
        "@type": "SpecificFlightCriteria", carrier: f.carrier, flightNumber: f.number,
        departureDate: f.Departure.date, departureTime: f.Departure.time,
        arrivalDate: f.Arrival.date, arrivalTime: f.Arrival.time,
        from: f.Departure.location, to: f.Arrival.location,
        cabin: fp.cabin, classOfService: fp.classOfService, segmentSequence: fs.sequence,
    };
    if (brand) c.brandTier = brand.tier;
    if (f.AvailabilitySourceCode) c.AvailabilitySourceCode = f.AvailabilitySourceCode;
    if (fs.boundFlightsInd) c.boundFlightsInd = true;
    return c;
});
const price = {
    "@type": "OfferQueryBuildFromProducts",
    BuildFromProductsRequest: {
        "@type": "BuildFromProductsRequestAir",
        PassengerCriteria: [{ "@type": "PassengerCriteria", number: 1, passengerTypeCode: "ADT" }],
        ProductCriteriaAir: [{ "@type": "ProductCriteriaAir", sequence: 1, SpecificFlightCriteria: criteria }],
    },
    validateInventoryInd: true,
};
pm.collectionVariables.set("pricePayload", JSON.stringify(price));
pm.test("an offer to price", () => pm.expect(criteria.length).to.be.above(0));
console.log("offer", criteria.map(c => c.carrier + c.flightNumber + " " + c.classOfService).join(", "),
            pbo.BestCombinablePrice && pbo.BestCombinablePrice.TotalPrice);
'''
price_test = OK + no_errors("OfferListResponse") + r'''
const offer = body.OfferListResponse.OfferID[0];
pm.test("priced", () => pm.expect(offer.Price.TotalPrice).to.be.above(0));
console.log("priced", offer.Price.TotalPrice, offer.Price.CurrencyCode.value);
'''

# ---- 2 booking: hold ----
open_test = OK + no_errors("ReservationResponse") + r'''
const id = body.ReservationResponse.Reservation.Identifier.value;
pm.test("workbench opened", () => pm.expect(id).to.be.a("string"));
pm.collectionVariables.set("workbenchId", id);
'''
traveler_body = {
    "@type": "Traveler", "id": "trav_1", "passengerTypeCode": "ADT", "gender": "Male", "birthDate": "1986-11-11",
    "PersonName": {"@type": "PersonNameDetail", "Given": "TEST", "Surname": "TRAVELER"},
    "Telephone": [{"@type": "Telephone", "id": "telephone_1", "countryAccessCode": "976", "phoneNumber": "99112233", "role": "Home"}],
    "Email": [{"value": "test.traveler@example.com"}],
}
commit_body = {"@type": "ReservationQueryCommitReservation"}
commit_test = OK + no_errors("ReservationResponse") + r'''
const r = body.ReservationResponse.Reservation;
const loc = (r.Receipt || []).map(x => x.Confirmation && x.Confirmation.Locator).find(l => l && l.source === "1G");
pm.test("record locator", () => pm.expect(loc && loc.value).to.be.a("string"));
if (loc) { pm.collectionVariables.set("locator", loc.value); console.log("locator", loc.value); }
const docs = (r.Receipt || []).flatMap(x => x.Document || []).map(d => d.Number).filter(Boolean);
if (docs.length) { pm.collectionVariables.set("ticketNumber", docs[0]); console.log("tickets", docs.join(", ")); }
'''

# ---- 3 issue ----
issue_open_test = open_test + r'''
const o = body.ReservationResponse.Reservation.Offer[0];
pm.collectionVariables.set("offerRef", o.id);
pm.collectionVariables.set("offerIdentifier", o.Identifier.value);
pm.collectionVariables.set("offerTotal", o.Price.TotalPrice);
pm.collectionVariables.set("offerCurrency", o.Price.CurrencyCode.value);
'''
fop_test = OK + no_errors("FormOfPaymentResponse") + r'''
pm.collectionVariables.set("fopIdentifier", body.FormOfPaymentResponse.FormOfPayment.Identifier.value);
'''
payment_body = '''{
  "@type": "Payment",
  "id": "payment_1",
  "Amount": { "code": "{{offerCurrency}}", "minorUnit": 2, "currencySource": "Charged", "value": {{offerTotal}} },
  "FormOfPaymentIdentifier": { "id": "formOfPayment_1", "FormOfPaymentRef": "formOfPayment_1",
    "Identifier": { "authority": "Travelport", "value": "{{fopIdentifier}}" } },
  "OfferIdentifier": [ { "id": "{{offerRef}}", "offerRef": "{{offerRef}}",
    "Identifier": { "authority": "Travelport", "value": "{{offerIdentifier}}" } } ]
}'''

wb = "/air/book/session/reservationworkbench"
def wbp(svc, suffix): return f"/{svc}/reservationworkbench/{{{{workbenchId}}}}{suffix}"
locq = [("Locator", "{{locator}}")]

items = [
    {"name": "1 - Offers", "item": [
        req("Search (offers.Search)", "POST", "/air/catalog/search/catalogproductofferings", search_body, search_test, search_pre),
        req("Price (offers.Price)", "POST", "/air/price/offers/buildfromproducts", "{{pricePayload}}", price_test),
    ]},
    {"name": "2 - Booking.Hold", "item": [
        req("Open workbench", "POST", wb, {"@type": "ReservationID"}, open_test),
        req("Add traveler", "POST", wbp("air/book/traveler", "/travelers"), traveler_body, OK + no_errors("TravelerResponse")),
        req("Add offer", "POST", wbp("air/book/airoffer", "/offers/buildfromproducts"), "{{pricePayload}}", OK + no_errors("OfferListResponse")),
        req("Commit (hold)", "POST", "/air/book/reservation/reservations/{{workbenchId}}", commit_body, commit_test),
    ]},
    {"name": "3 - Booking.Get", "item": [
        req("Retrieve", "GET", "/air/book/reservation/reservations/{{locator}}", None, commit_test),
    ]},
    {"name": "4 - Booking.Issue (runIssue=true)", "item": [
        req("Workbench from locator", "POST", wb + "/buildfromlocator", None, issue_open_test, guard("runIssue"), locq),
        req("Add cash form of payment", "POST", wbp("air/payment", "/formofpayment"),
            {"@type": "FormOfPaymentCash", "id": "formOfPayment_1", "FormOfPaymentRef": "formOfPayment_1"}, fop_test, guard("runIssue")),
        req("Add payment", "POST", wbp("air/paymentoffer", "/payments"), payment_body, OK + no_errors("PaymentResponse"), guard("runIssue")),
        req("Commit (ticket)", "POST", "/air/book/reservation/reservations/{{workbenchId}}", commit_body, commit_test, guard("runIssue")),
    ]},
    {"name": "5 - Tickets (runIssue=true)", "item": [
        req("Get ticket", "GET", "/air/ticket/tickets/{{ticketNumber}}", None,
            OK + no_errors("TicketListResponse") + 'pm.test("ticket", () => pm.expect(body.TicketListResponse.TicketID.length).to.be.above(0));\n', guard("runIssue")),
        req("Void ticket", "PUT", "/air/ticket/tickets/updatestatus/{{ticketNumber}}", {"TicketQueryUpdateTicket": {}}, OK, guard("runIssue")),
    ]},
    {"name": "6 - Booking.Cancel", "item": [
        req("Workbench from locator", "POST", wb + "/buildfromlocator", None, open_test, "", locq),
        req("Cancel all items", "POST", wbp("book", "/reservations/cancelitems"), {"@type": "CancelRequest", "cancelAllInd": True}, OK + no_errors("ReservationResponse")),
        req("Commit (cancel)", "POST", "/air/book/reservation/reservations/{{workbenchId}}", commit_body, OK + no_errors("ReservationResponse")),
    ]},
]

collection = {
    "info": {"name": "travelport-flights-sdk", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json",
             "description": "The calls the Go SDK makes, in order: offers.Search, offers.Price, booking.Hold/Get/Issue/Cancel, tickets.Get/Void. "
                            "Run the folders top to bottom; each saves what the next needs. Issue and the ticket calls are skipped unless runIssue=true."},
    "event": [{"listen": "prerequest", "script": {"type": "text/javascript", "exec": js(collection_pre)}}],
    "variable": [{"key": k, "value": ""} for k in ["accessToken", "tokenExpires", "departureDate", "pricePayload", "workbenchId",
                                                    "locator", "offerRef", "offerIdentifier", "offerTotal", "offerCurrency", "fopIdentifier", "ticketNumber"]],
    "item": items,
}
env = {"name": "Travelport pre-production", "values": [
    {"key": k, "value": v, "type": t, "enabled": True} for k, v, t in [
        ("baseURL", "https://api.pp.travelport.net", "default"),
        ("authURL", "https://auth.pp.travelport.net/oauth/token", "default"),
        ("version", "11", "default"),
        ("username", "", "secret"), ("password", "", "secret"),
        ("clientId", "", "secret"), ("clientSecret", "", "secret"), ("accessGroup", "", "secret"), ("pcc", "", "secret"),
        ("origin", "SYD", "default"), ("destination", "MEL", "default"), ("daysAhead", "30", "default"),
        ("runIssue", "false", "default"),
    ]]}
json.dump(collection, open(f"{out}/travelport-flights-sdk.postman_collection.json", "w"), indent=2)
json.dump(env, open(f"{out}/preprod.postman_environment.json", "w"), indent=2)
