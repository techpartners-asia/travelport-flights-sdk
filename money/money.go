// Package money is the SDK's amount type.
//
// Travelport sends prices as JSON numbers (872.8) with the currency's decimal
// places beside them, or not at all. The SDK converts them once, at the
// boundary, into integer minor units, so no caller adds floats.
package money

import (
	"fmt"
	"math"
	"strconv"
)

// defaultExponent is used when Travelport omits decimalPlace. Most fare
// currencies (USD, EUR, AUD) have two.
const defaultExponent = 2

// Money is an amount in a currency.
type Money struct {
	// Minor is the amount in the currency's smallest unit: 87280 for 872.80.
	Minor int64
	// Currency is the ISO 4217 code.
	Currency string
	// Exponent is the number of decimal places Minor carries: 2 for AUD, 0 for MNT.
	Exponent int
}

// FromFloat converts a wire amount. exponent < 0 means "not sent" and uses 2.
// It rounds to the nearest minor unit, which absorbs float noise such as
// 872.8 arriving as 872.7999999.
func FromFloat(v float64, currency string, exponent int) Money {
	if exponent < 0 {
		exponent = defaultExponent
	}
	return Money{
		Minor:    int64(math.Round(v * math.Pow10(exponent))),
		Currency: currency,
		Exponent: exponent,
	}
}

// IsZero reports whether the amount is zero.
func (m Money) IsZero() bool { return m.Minor == 0 }

// Decimal renders the amount with exactly Exponent decimals: "872.80".
func (m Money) Decimal() string {
	if m.Exponent == 0 {
		return strconv.FormatInt(m.Minor, 10)
	}
	sign := ""
	minor := m.Minor
	if minor < 0 {
		sign, minor = "-", -minor
	}
	unit := int64(math.Pow10(m.Exponent))
	return fmt.Sprintf("%s%d.%0*d", sign, minor/unit, m.Exponent, minor%unit)
}

// Float64 is the amount as a float, for sending back to Travelport (which
// wants a JSON number) and nothing else.
func (m Money) Float64() float64 {
	return float64(m.Minor) / math.Pow10(m.Exponent)
}

// String renders "872.80 AUD".
func (m Money) String() string { return m.Decimal() + " " + m.Currency }
