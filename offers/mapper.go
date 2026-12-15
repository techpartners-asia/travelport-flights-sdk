package offers

import (
	"strconv"
	"strings"

	"github.com/techpartners-asia/travelport-flights-sdk/internal/mapping"
	"github.com/techpartners-asia/travelport-flights-sdk/internal/travelport/dto"
	"github.com/techpartners-asia/travelport-flights-sdk/itinerary"
	"github.com/techpartners-asia/travelport-flights-sdk/money"
)

// refs indexes a search reply's reference lists, which the offerings point
// into by id.
type refs struct {
	flights  map[string]dto.Flight
	products map[string]dto.Product
	brands   map[string]dto.Brand
}

func newRefs(lists []dto.ReferenceList) refs {
	r := refs{flights: map[string]dto.Flight{}, products: map[string]dto.Product{}, brands: map[string]dto.Brand{}}
	for _, l := range lists {
		for _, f := range l.Flight {
			r.flights[f.Id] = f
		}
		for _, p := range l.Product {
			r.products[p.Id] = p
		}
		for _, b := range l.Brand {
			r.brands[b.Id] = b
		}
	}
	return r
}

// journey is one offering per leg, in leg order.
type journey []dto.ProductBrandOffering

// mapSearch turns a Journey-representation reply into offers. Each leg comes
// back as its own CatalogProductOffering; offerings of different legs that
// share a CombinabilityCode combine into one journey, priced at the first
// leg's BestCombinablePrice.
func mapSearch(resp *dto.CatalogProductOfferingsResponse, legCount int, who itinerary.Itinerary, maxOffers int) []Offer {
	if resp == nil || resp.CatalogProductOfferings == nil {
		return nil
	}
	r := newRefs(resp.ReferenceList)
	var out []Offer
	for _, j := range journeys(resp.CatalogProductOfferings.CatalogProductOffering, legCount, maxOffers) {
		if o, ok := mapOffer(j, r, who); ok {
			out = append(out, o)
		}
	}
	return out
}

func journeys(offerings []dto.CatalogProductOffering, legCount, maxOffers int) []journey {
	groups, order := groupByCode(offerings, legCount)
	var out []journey
	for _, code := range order {
		out = combine(out, groups[code], maxOffers)
		if len(out) >= maxOffers {
			break
		}
	}
	return out
}

// groupByCode buckets each leg's offerings by combinability code, keeping the
// order codes first appear in, which is Travelport's price order.
func groupByCode(offerings []dto.CatalogProductOffering, legCount int) (map[string][][]dto.ProductBrandOffering, []string) {
	g := grouping{groups: map[string][][]dto.ProductBrandOffering{}, legCount: legCount}
	for _, o := range offerings {
		leg := legIndex(o.Sequence, legCount)
		if leg < 0 {
			continue
		}
		for _, opt := range o.ProductBrandOptions {
			for i, pbo := range opt.ProductBrandOffering {
				g.add(leg, comboCode(pbo, legCount, o.Id, i), pbo)
			}
		}
	}
	return g.groups, g.order
}

type grouping struct {
	groups   map[string][][]dto.ProductBrandOffering
	order    []string
	legCount int
}

func (g *grouping) add(leg int, code string, pbo dto.ProductBrandOffering) {
	if code == "" {
		return
	}
	if _, ok := g.groups[code]; !ok {
		g.groups[code] = make([][]dto.ProductBrandOffering, g.legCount)
		g.order = append(g.order, code)
	}
	g.groups[code][leg] = append(g.groups[code][leg], pbo)
}

// legIndex maps an offering's 1-based sequence to a leg. A one-way reply may
// omit the sequence.
func legIndex(sequence, legCount int) int {
	if legCount == 1 {
		return 0
	}
	if sequence < 1 || sequence > legCount {
		return -1
	}
	return sequence - 1
}

// comboCode is the offering's combinability code. One-way offerings need
// none, so each gets a key of its own.
func comboCode(pbo dto.ProductBrandOffering, legCount int, offeringID string, i int) string {
	if len(pbo.CombinabilityCode) > 0 {
		return pbo.CombinabilityCode[0]
	}
	if legCount == 1 {
		return offeringID + "#" + strconv.Itoa(i)
	}
	return ""
}

// combine appends the cartesian product of one code's per-leg options to out,
// up to maxOffers. A code missing a leg forms no journey.
func combine(out []journey, perLeg [][]dto.ProductBrandOffering, maxOffers int) []journey {
	partial := []journey{{}}
	for _, options := range perLeg {
		if len(options) == 0 {
			return out
		}
		next := make([]journey, 0, len(partial)*len(options))
		for _, p := range partial {
			for _, o := range options {
				next = append(next, append(append(journey{}, p...), o))
			}
		}
		partial = next
	}
	for _, j := range partial {
		if len(out) >= maxOffers {
			break
		}
		out = append(out, j)
	}
	return out
}

// mapOffer prices one journey for the travellers of who, which has no legs yet.
func mapOffer(j journey, r refs, who itinerary.Itinerary) (Offer, bool) {
	price := j[0].BestCombinablePrice
	if price == nil {
		return Offer{}, false
	}
	o := Offer{
		Itinerary: who,
		Price:     mapPrice(price.CurrencyCode, price.Base, price.TotalTaxes, price.TotalFees, price.TotalPrice, price.PriceBreakdown),
	}
	ids := make([]string, 0, len(j))
	unknown := false
	for _, pbo := range j {
		leg, product, ok := mapLeg(pbo, r)
		if !ok {
			return Offer{}, false
		}
		ids = append(ids, product)
		o.Legs = append(o.Legs, leg)
		brand := brandOf(pbo, r)
		o.Brands = append(o.Brands, Brand{Name: brand.Name, Tier: brand.Tier})
		switch brandRefund(brand) {
		case NonRefundable:
			o.Refund = NonRefundable
		case RefundUnknown:
			unknown = true
		}
	}
	if o.Refund != NonRefundable {
		o.Refund = Refundable
		if unknown {
			o.Refund = RefundUnknown
		}
	}
	o.ID = strings.Join(ids, "+")
	return o, true
}

func mapLeg(pbo dto.ProductBrandOffering, r refs) (itinerary.Leg, string, bool) {
	if len(pbo.Product) == 0 {
		return itinerary.Leg{}, "", false
	}
	ref := pbo.Product[0].ProductRef
	product, ok := r.products[ref]
	if !ok || len(product.FlightSegment) == 0 {
		return itinerary.Leg{}, "", false
	}
	var leg itinerary.Leg
	for _, fs := range product.FlightSegment {
		if fs.Flight == nil {
			return itinerary.Leg{}, "", false
		}
		f, ok := r.flights[fs.Flight.FlightRef]
		if !ok {
			return itinerary.Leg{}, "", false
		}
		fp := mapping.FlightProduct(product.PassengerFlight, fs.Sequence, "")
		seg := mapping.Segment(mapping.FromFlight(f), fp, brandTiers(r.brands))
		seg.Married = fs.BoundFlightsInd != nil && *fs.BoundFlightsInd
		leg.Segments = append(leg.Segments, seg)
	}
	return leg, ref + brandSuffix(pbo), true
}

func brandSuffix(pbo dto.ProductBrandOffering) string {
	if pbo.Brand == nil || pbo.Brand.BrandRef == "" {
		return ""
	}
	return "/" + pbo.Brand.BrandRef
}

// brandTiers maps brand ids to their tiers, which segments carry.
func brandTiers(brands map[string]dto.Brand) map[string]int {
	out := make(map[string]int, len(brands))
	for id, b := range brands {
		out[id] = b.Tier
	}
	return out
}

func brandOf(pbo dto.ProductBrandOffering, r refs) dto.Brand {
	if pbo.Brand == nil {
		return dto.Brand{}
	}
	return r.brands[pbo.Brand.BrandRef]
}

// brandRefund reads the brand's "Refund" attribute.
func brandRefund(b dto.Brand) Refundability {
	for _, a := range b.BrandAttribute {
		if !strings.EqualFold(string(a.Classification), "Refund") || a.Inclusion == "" {
			continue
		}
		if strings.EqualFold(string(a.Inclusion), "Not Offered") {
			return NonRefundable
		}
		return Refundable
	}
	return RefundUnknown
}

func mapPrice(cur *dto.CurrencyCode, base, taxes, fees, total float64, breakdown []dto.PriceBreakdown) Price {
	p := Price{
		Total: mapping.Amount(total, cur),
		Base:  mapping.Amount(base, cur),
		Taxes: mapping.Amount(taxes, cur),
		Fees:  mapping.Amount(fees, cur),
	}
	for _, b := range breakdown {
		if b.Amount == nil {
			continue
		}
		pp := PassengerPrice{
			Type:            itinerary.PassengerType(b.RequestedPassengerType),
			Count:           b.Quantity,
			Base:            mapping.Amount(b.Amount.Base, cur),
			Total:           mapping.Amount(b.Amount.Total, cur),
			FareCalculation: b.FareCalculation,
		}
		pp.Taxes, pp.TaxItems = taxesOf(b.Amount.Taxes, cur)
		p.PerPassenger = append(p.PerPassenger, pp)
	}
	return p
}

func taxesOf(t *dto.Taxes, cur *dto.CurrencyCode) (money.Money, []Tax) {
	if t == nil {
		return mapping.Amount(0, cur), nil
	}
	items := make([]Tax, 0, len(t.Tax))
	for _, x := range t.Tax {
		items = append(items, Tax{Code: x.TaxCode, Amount: mapping.Amount(x.Value, cur)})
	}
	return mapping.Amount(t.TotalTaxes, cur), items
}
