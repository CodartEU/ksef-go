package fa3

import (
	"math/big"
	"strings"
)

// VAT rates (P_12), as TStawkaPodatku spells them.
const (
	// Stawka23 is the standard rate.
	Stawka23 = "23"
	// Stawka22 is the former standard rate.
	Stawka22 = "22"
	// Stawka8 is the first reduced rate.
	Stawka8 = "8"
	// Stawka7 is the former first reduced rate.
	Stawka7 = "7"
	// Stawka5 is the second reduced rate.
	Stawka5 = "5"
	// Stawka4 and Stawka3 are not supported by the builder. The schema does not name
	// their summary field; only P_13_4, the flat rate for taxis, is left for them.
	Stawka4 = "4"
	// Stawka3 is not supported by the builder, see Stawka4.
	Stawka3 = "3"
	// Stawka0KR is 0% on domestic supplies, except Stawka0WDT and Stawka0EX.
	Stawka0KR = "0 KR"
	// Stawka0WDT is 0% on an intra-Community supply of goods.
	Stawka0WDT = "0 WDT"
	// Stawka0EX is 0% on an export of goods.
	Stawka0EX = "0 EX"
	// StawkaZW is an exempt supply. It needs [InvoiceBuilder.SetExemption].
	StawkaZW = "zw"
	// StawkaOO is a supply under the domestic reverse charge.
	StawkaOO = "oo"
	// StawkaNPI is a supply outside Poland, except StawkaNPII and OSS. It needs
	// [InvoiceBuilder.SetReverseCharge].
	StawkaNPI = "np I"
	// StawkaNPII is a service under art. 100 ust. 1 pkt 4 of the VAT Act.
	StawkaNPII = "np II"
)

// Summary fields of the net values. The VAT is in the P_14 field with the same
// ending, if there is one.
const (
	netStandard      = "P_13_1"
	netReduced       = "P_13_2"
	netSecondReduced = "P_13_3"
	netZeroDomestic  = "P_13_6_1"
	netZeroWDT       = "P_13_6_2"
	netZeroExport    = "P_13_6_3"
	netExempt        = "P_13_7"
	netAbroad        = "P_13_8"
	netServices      = "P_13_9"
	netReverseCharge = "P_13_10"
)

// vatRate is what a code in P_12 means for the summary.
type vatRate struct {
	percent int64  // 0 if there is no VAT
	field   string // summary field of the net value
}

// lookupRate returns false for codes that the schema does not know, and for
// Stawka4 and Stawka3.
func lookupRate(code string) (vatRate, bool) {
	switch code {
	case Stawka23:
		return vatRate{23, netStandard}, true
	case Stawka22:
		return vatRate{22, netStandard}, true
	case Stawka8:
		return vatRate{8, netReduced}, true
	case Stawka7:
		return vatRate{7, netReduced}, true
	case Stawka5:
		return vatRate{5, netSecondReduced}, true
	case Stawka0KR:
		return vatRate{0, netZeroDomestic}, true
	case Stawka0WDT:
		return vatRate{0, netZeroWDT}, true
	case Stawka0EX:
		return vatRate{0, netZeroExport}, true
	case StawkaZW:
		return vatRate{0, netExempt}, true
	case StawkaNPI:
		return vatRate{0, netAbroad}, true
	case StawkaNPII:
		return vatRate{0, netServices}, true
	case StawkaOO:
		return vatRate{0, netReverseCharge}, true
	default:
		return vatRate{}, false
	}
}

// summaryField is a P_13 field of an invoice with the P_14 fields that belong
// to it. vat and vatPLN are nil if there are none.
type summaryField struct {
	name             string // of the P_13 field
	net, vat, vatPLN **string
}

func (f *summaryField) vatName() string { return "P_14_" + strings.TrimPrefix(f.name, "P_13_") }

// summaryFields returns the fields that the builder uses.
func summaryFields(fa *Fa) []summaryField {
	return []summaryField{
		{netStandard, &fa.P_13_1, &fa.P_14_1, &fa.P_14_1W},
		{netReduced, &fa.P_13_2, &fa.P_14_2, &fa.P_14_2W},
		{netSecondReduced, &fa.P_13_3, &fa.P_14_3, &fa.P_14_3W},
		{netZeroDomestic, &fa.P_13_6_1, nil, nil},
		{netZeroWDT, &fa.P_13_6_2, nil, nil},
		{netZeroExport, &fa.P_13_6_3, nil, nil},
		{netExempt, &fa.P_13_7, nil, nil},
		{netAbroad, &fa.P_13_8, nil, nil},
		{netServices, &fa.P_13_9, nil, nil},
		{netReverseCharge, &fa.P_13_10, nil, nil},
	}
}

// sums are the amounts of one summary field.
type sums struct {
	net, vat, vatPLN *big.Rat
}

// summarize adds up the lines of one state of the invoice, by summary field.
// exchangeRate is nil for an invoice in PLN.
func summarize(lines []taxLine, vatPerLine bool, exchangeRate *big.Rat) map[string]sums {
	type rateSums struct{ net, vat *big.Rat }
	byRate := make(map[vatRate]rateSums)
	for _, line := range lines {
		s, ok := byRate[line.rate]
		if !ok {
			s = rateSums{new(big.Rat), new(big.Rat)}
			byRate[line.rate] = s
		}
		s.net.Add(s.net, line.net)
		if vatPerLine {
			s.vat.Add(s.vat, line.vat())
		}
	}

	byField := make(map[string]sums)
	for rate, s := range byRate {
		if !vatPerLine {
			s.vat = round(percentOf(s.net, rate.percent))
		}
		f, ok := byField[rate.field]
		if !ok {
			f = sums{new(big.Rat), new(big.Rat), new(big.Rat)}
			byField[rate.field] = f
		}
		f.net.Add(f.net, s.net)
		f.vat.Add(f.vat, s.vat)
	}
	if exchangeRate != nil {
		for _, f := range byField {
			f.vatPLN.Set(round(new(big.Rat).Mul(f.vat, exchangeRate)))
		}
	}
	return byField
}

// taxLine is what the summary needs to know about a line.
type taxLine struct {
	rate vatRate
	net  *big.Rat
}

func (l taxLine) vat() *big.Rat { return round(percentOf(l.net, l.rate.percent)) }

// subtract turns after into the difference between after and before.
func subtract(after, before map[string]sums) {
	for field, b := range before {
		a, ok := after[field]
		if !ok {
			a = sums{new(big.Rat), new(big.Rat), new(big.Rat)}
			after[field] = a
		}
		a.net.Sub(a.net, b.net)
		a.vat.Sub(a.vat, b.vat)
		a.vatPLN.Sub(a.vatPLN, b.vatPLN)
	}
}
