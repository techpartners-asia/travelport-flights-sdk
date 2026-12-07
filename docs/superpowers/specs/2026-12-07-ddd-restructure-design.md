# DDD restructure: Travelport Flights SDK

**Date:** 2026-12-07
**Status:** Implemented

## Problem

The first version was one flat package (`flights`) with roughly 50 methods, one
per DevKit request. Each took and returned the generated wire structs. That
made Travelport's JSON the public API:
- prices came back as `float64`, dates as strings;
- every object needed its `@type` set by hand;
- joining legs by `CombinabilityCode` was left to the caller;
- the workbench flow (open, add travellers, add offer, commit, discard on
  failure) was left to the caller.

## Decisions

Same shape as amadeus-hotel-integration:

| Decision | Choice |
|---|---|
| Layout | context per package, flat; wire DTOs under `internal/` |
| Contexts | `offers` (search, price), `booking` (hold, get, issue, cancel), `tickets` (get, void) |
| Shared kernel | `itinerary` (passengers, legs, segments), `money` |
| Wire types | the generated spec structs, moved to `internal/travelport/dto` |
| Transport | `internal/travelport.Client`: per-instance token cache, `Do[T]`, one 401 retry |
| Errors | `apierr.APIError` wrapping sentinels; `ErrRejected` for 2xx-with-errors |
| Compatibility | broken freely: v0, no consumers |

`itinerary` exists because offers produce it, and booking must send it back.
Both contexts rebuild the same `OfferQueryBuildFromProducts` from it. The
builder sits in `internal/mapping`, which both import, so neither context
imports the other's internals.

Issuing tickets lives in `booking`, not `tickets`. A ticket is issued against
a reservation (workbench from locator → form of payment → payment → commit),
and the result is the reservation with its tickets.

## Implementation notes

- **Money.** Travelport sends JSON numbers. The SDK rounds them once into
  integer minor units. A `decimalPlace` of 0 decodes the same as an absent one,
  so zero-decimal currencies render with two decimals; the value is unaffected.
- **Local times.** Departure and arrival are airport wall-clock times with no
  zone. They are carried as `time.Time` in UTC, and `Leg.Duration` sums segment
  flight times rather than subtracting across zones.
- **Workbench hygiene.** A failure after opening a workbench sends DELETE
  (ignore workbench), so no half-built booking can be committed later.
- **Logging.** One Debug record per call with metadata and Travelport's
  messages. Bodies are never logged, because they carry passport and contact
  data. The token exchange logs nothing.
- **Production URLs** are not hard-coded, because the onboarding gives them.
  `BaseURL`/`AuthURL` default to pre-production.

## Fixtures

Every `testdata/*.json` is a DevKit example response. That covers:
- search: a trimmed round trip, 12 journeys;
- price;
- the hold sequence: workbench, traveller, add offer, commit;
- issue: workbench from locator, form of payment, payment, ticketed commit;
- cancel: cancel items and the cancelled commit;
- a ticketed retrieve, and a ticket display.

## Not done

- Seat maps, ancillaries, exchanges, queues, remarks, divide, document history
  and fare-rule text. The generated types still cover them. Each needs a
  domain shape before it gets a service.
- Card payment for `Issue`; only agency cash is supported.
- The live suite has passed authentication only. Search onward needs an access
  group.
