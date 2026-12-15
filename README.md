# travelport-flights-sdk (Go)

Go client for the Travelport TripServices **Flights API v11 (GDS)**: search,
price, hold, ticket, cancel. It is built from the *V11 GDS Air Full Payload
DevKit v26.11.1* and laid out like
[amadeus-hotel-integration](https://github.com/techpartners-asia/amadeus-hotel-integration):
bounded contexts, domain types, and Travelport's wire format hidden under
`internal/`.

```bash
go get github.com/techpartners-asia/travelport-flights-sdk
```

```go
client, err := sdk.New(sdk.Config{
    Username:     os.Getenv("TRAVELPORT_USERNAME"),
    Password:     os.Getenv("TRAVELPORT_PASSWORD"),
    ClientID:     os.Getenv("TRAVELPORT_CLIENT_ID"),
    ClientSecret: os.Getenv("TRAVELPORT_CLIENT_SECRET"),
    AccessGroup:  os.Getenv("TRAVELPORT_ACCESS_GROUP"), // or PCC: "79JP_1G" (TVP-PCC-CORE)
    // BaseURL/AuthURL default to pre-production (api.pp / auth.pp.travelport.net).
})

found, _ := client.Offers.Search(ctx, offers.SearchQuery{
    Routes:     []offers.Route{{From: "ULN", To: "ICN", Date: day}},
    Passengers: itinerary.Passengers{Adults: 1},
})
// With Children, set ChildAges too: left empty, every child is priced at age 8.
priced, _ := client.Offers.Price(ctx, found[0])        // live inventory + fare rules
held, _ := client.Booking.Hold(ctx, booking.HoldRequest{Offer: priced.Offer, Travelers: travelers})
ticketed, _ := client.Booking.Issue(ctx, held.Locator) // agency cash payment
_ = client.Tickets.Void(ctx, ticketed.Tickets[0].Number)
_, _ = client.Booking.Cancel(ctx, held.Locator)
```

## Layout

| Package | What it does |
|---|---|
| `sdk` (root) | `Config`, `New`, `Client{Offers, Booking, Tickets}`, error aliases |
| `offers` | `Search` (journeys joined across legs), `Price` (re-price + penalties, baggage) |
| `booking` | `Hold`, `Get`, `Issue`, `Cancel`, all through a reservation workbench |
| `tickets` | `Get`, `Void` |
| `itinerary` | shared kernel: `Passengers`, `Leg`, `Segment`, `Cabin` |
| `money` | `Money` in integer minor units |
| `apierr` | `APIError`, sentinels, `ValidationError` |
| `internal/travelport` | OAuth token cache, transport, `Do[T]` |
| `internal/travelport/dto` | wire structs generated from the OpenAPI spec |
| `internal/mapping` | wire ↔ itinerary translation shared by contexts |
| `internal/travelporttest` | fake Travelport server for the tests |

## Errors

Every call returns `*sdk.APIError` (status, Travelport messages, transaction id)
or a `ValidationError` raised before any network call. Match the kind:

```go
errors.Is(err, sdk.ErrRejected)   // 2xx with errors only: no seats, fare gone, sell failed
errors.Is(err, sdk.ErrNotFound)   // unknown locator or ticket
errors.Is(err, sdk.ErrServer)     // 5xx, worth retrying
errors.Is(err, sdk.ErrValidation) // the SDK refused the request
```

## Tests

```bash
go test ./...                                   # offline, against DevKit replies
go test -tags live -v ./livetest                # pre-production; needs TRAVELPORT_* env
TP_DEVKIT=/path/to/devkit.json go test ./internal/travelport/dto  # generated types vs every DevKit example
```

Regenerate the wire types after a spec update with `go generate ./internal/travelport/dto`.

## Postman

`postman/` holds a collection of exactly the calls the SDK makes, in order:
offers.Search → offers.Price → booking.Hold → Get → Issue → tickets.Get/Void → booking.Cancel.
Each request saves what the next needs (price payload, workbench id, locator, ticket number).
Import it with `preprod.postman_environment.json`, fill in the secret values, and run the
folders top to bottom. Issue and the ticket calls are skipped unless `runIssue=true`.

```bash
npx newman run postman/travelport-flights-sdk.postman_collection.json \
  -e postman/preprod.postman_environment.json \
  --env-var username=... --env-var password=... --env-var clientId=... \
  --env-var clientSecret=... --env-var accessGroup=...   # or --env-var pcc=79JP_1G
```

Regenerate after changing a flow with `python3 -I tools/postman.py postman`.

## Not covered

Seat maps, ancillaries, exchanges, queues, remarks, order divide and fare-rule
text are in the spec and the generated types but have no domain service yet.
See `docs/superpowers/specs/2026-12-07-ddd-restructure-design.md`.
