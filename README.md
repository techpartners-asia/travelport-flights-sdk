# travelport-flights-sdk (Go)

```bash
go get github.com/techpartners-asia/travelport-flights-sdk
```

Import as `flights "github.com/techpartners-asia/travelport-flights-sdk"`.

Go client for the Travelport TripServices **Flights API v11 (GDS)**, built from the
*V11 GDS Air Full Payload DevKit v26.11.1* Postman collection. Every request in that kit
has a method here; anything else can go through `Client.Do`.

```go
c, err := flights.New(flights.Config{
    Username: os.Getenv("TP_USERNAME"), Password: os.Getenv("TP_PASSWORD"),
    ClientID: os.Getenv("TP_CLIENT_ID"), ClientSecret: os.Getenv("TP_CLIENT_SECRET"),
    AccessGroup: os.Getenv("TP_ACCESS_GROUP"),
    // BaseURL/AuthURL default to pre-production (api.pp / auth.pp.travelport.net)
})

ctx := context.Background()
search, _ := c.Search(ctx, searchBody, flights.WithHeader("taxBreakDown", "true"))
priced, _ := c.Price(ctx, priceBody)
wbResp, _ := c.CreateWorkbench(ctx, nil)
_, _ = c.AddTraveler(ctx, wbID, travelerBody)
_, _ = c.AddOffer(ctx, wbID, offerBody)
held, _ := c.Commit(ctx, wbID, nil)               // held booking (PNR)
_, _ = c.CreateWorkbenchFromLocator(ctx, pnr)     // later: ticket it
_, _ = c.AddFormOfPayment(ctx, wbID2, fopBody)
_, _ = c.AddPayment(ctx, wbID2, paymentBody)
_, _ = c.Commit(ctx, wbID2, nil)
```

- Requests and responses are typed Go structs generated from the Flights OpenAPI spec
  v11.37.3 (`openapi/`, from https://app.swaggerhub.com/apis/TravelportAPI/TPAirExchangeAncillaries)
  into `types_gen.go`. Polymorphic (`@type`) base types carry the fields of all their subtypes,
  so set `Type` to the concrete `@type` you send. Regenerate with `go generate ./...`.
- Where the spec is wrong, `flights.go` overrides it: `AddAncillaryOffer` → `AncillaryOfferResponse`,
  `DivideReservation` → `DivideResponse`. For payloads the spec can't express (the DevKit sends a few
  fields it lacks, e.g. `SpecialServiceID`, `FareSelectionDetail`), use `c.Do(ctx, method, path, anyBody)`.
- OAuth (password grant) tokens are cached and refreshed 60s before expiry.
- Non-2xx responses return `*flights.APIError` with status and body.
- Some kit requests send a different `Content-Version` (e.g. `6_1` for workbench retrieve);
  override per call with `flights.WithHeader("Content-Version", "6_1")`.

```bash
go test ./...
```

Check the generated types against every DevKit example (all 83 responses decode; spec gaps are logged):

```bash
TP_DEVKIT="/path/to/V11 JSON API Dev Kit GDS Air Full Payload Path v26.11.1.json" go test -run DevKit -v ./...
```
