package fa3

import (
	"math/big"
	"regexp"
)

// Patterns of the decimal types of the schema.
var (
	amountPattern   = regexp.MustCompile(`^-?([1-9]\d{0,15}|0)(\.\d{1,2})?$`) // TKwotowy
	pricePattern    = regexp.MustCompile(`^-?([1-9]\d{0,13}|0)(\.\d{1,8})?$`) // TKwotowy2
	quantityPattern = regexp.MustCompile(`^-?([1-9]\d{0,15}|0)(\.\d{1,6})?$`) // TIlosci
)

// amountDecimals is the number of decimal places of amounts, in every currency.
const amountDecimals = 2

// round rounds to two decimal places, half away from zero: 0.005 becomes 0.01
// and -0.005 becomes -0.01. This is the only place where the package rounds.
//
// It is applied to
//   - the VAT on the net value of a rate, or of a line with
//     [InvoiceBuilder.SetVATPerLine],
//   - the VAT of a summary field in PLN,
//   - quantity × price − discount, to compare it with the net value of a line.
//
// A correction rounds both states like invoices and then subtracts them.
func round(x *big.Rat) *big.Rat {
	// FloatString is documented to round halves away from zero.
	rounded, _ := new(big.Rat).SetString(x.FloatString(amountDecimals))
	return rounded
}

// formatAmount prints an amount that needs no rounding.
func formatAmount(x *big.Rat) string { return x.FloatString(amountDecimals) }

// percentOf returns percent % of x without rounding.
func percentOf(x *big.Rat, percent int64) *big.Rat {
	const hundred = 100
	return new(big.Rat).Mul(x, big.NewRat(percent, hundred))
}
