package fa3

import (
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// formVariant is the 3 in FA(3).
const formVariant = 3

// assemble checks the data of the builder and turns them into an invoice.
func (b *InvoiceBuilder) assemble(now time.Time) (*Faktura, error) {
	c := &checker{}
	f := &Faktura{
		Naglowek: Naglowek{
			KodFormularza:     KodFormularza{Value: "FA", KodSystemowy: "FA (3)", WersjaSchemy: "1-0E"},
			WariantFormularza: formVariant,
			DataWytworzeniaFa: now.UTC().Format("2006-01-02T15:04:05Z"),
		},
		Podmiot1: b.seller(c),
		Podmiot2: b.podmiot2(c),
		Fa: Fa{
			KodWaluty:     b.currency,
			P_1:           c.date("Fa/P_1", b.issueDate, firstDate),
			P_2:           c.text("Fa/P_2", 0, b.number, maxText),
			P_6:           b.dateOfSupply(c),
			RodzajFaktury: b.invoiceType,
		},
	}
	fa := &f.Fa
	if !isCode(currencyCodes, b.currency) {
		c.add(CodeInvalid, "Fa/KodWaluty", 0, "is not a currency code of the schema")
	}
	b.addCorrection(c, fa)

	lines := b.checkLines(c)
	exchangeRate := b.checkExchangeRate(c, lines)
	fa.Adnotacje = b.annotations(c, lines)
	fa.FaWiersz = lines.invoiceLines(b, exchangeRate)
	fa.Platnosc = b.payment(c)
	var net, vat, gross *big.Rat
	if lines.complete {
		net, vat, gross = b.addTotals(c, fa, lines, exchangeRate)
		b.checkSplitPayment(c, lines, gross)
	}
	c.compareTotal("ExpectedTotals/Net", b.expected.Net, net)
	c.compareTotal("ExpectedTotals/VAT", b.expected.VAT, vat)
	c.compareTotal("ExpectedTotals/Gross", b.expected.Gross, gross)

	if len(c.errs) > 0 {
		return nil, &ValidationError{Errors: c.errs}
	}
	return f, nil
}

// -------------------------------------------------------------------------
// Parties, dates and payment
// -------------------------------------------------------------------------

func (b *InvoiceBuilder) seller(c *checker) Podmiot1 {
	p := Podmiot1{
		DaneIdentyfikacyjne: DaneIdentyfikacyjne{
			NIP:   c.nip("Podmiot1/DaneIdentyfikacyjne/NIP", b.sellerNIP),
			Nazwa: c.text("Podmiot1/DaneIdentyfikacyjne/Nazwa", 0, b.sellerName, maxLongText),
		},
		Adres: c.address("Podmiot1/Adres", b.sellerAddress),
	}
	if b.sellerEUPrefix != "" {
		p.PrefiksPodatnika = ptr(c.code("Podmiot1/PrefiksPodatnika", b.sellerEUPrefix, euCountryCodes, notEUCode))
	}
	return p
}

const (
	countryPL  = "PL"
	notCountry = "is not a country code of the schema"
	notEUCode  = "is not an EU VAT prefix of the schema"
)

func (b *InvoiceBuilder) podmiot2(c *checker) Podmiot2 {
	p := Podmiot2{DaneIdentyfikacyjne: b.buyer.identifier(c), JST: JSTNie, GV: GVNie}
	p.DaneIdentyfikacyjne.Nazwa = ptr(c.text("Podmiot2/DaneIdentyfikacyjne/Nazwa", 0, b.buyer.Name, maxLongText))
	address := c.address("Podmiot2/Adres", b.buyer.Address)
	p.Adres = &address
	if b.buyer.JST {
		p.JST = JSTTak
	}
	if b.buyer.GV {
		p.GV = GVTak
	}
	return p
}

// identifier returns the identifier of the buyer, without the name.
func (b *Buyer) identifier(c *checker) DaneIdentyfikacyjnePodmiot2 {
	const field = "Podmiot2/DaneIdentyfikacyjne"
	hasEU := b.EUPrefix != "" || b.EUVATNumber != ""
	hasOther := b.IDCountry != "" || b.ID != ""
	kinds := 0
	for _, given := range []bool{b.NIP != "", hasEU, hasOther, b.NoID} {
		if given {
			kinds++
		}
	}

	var id DaneIdentyfikacyjnePodmiot2
	switch {
	case kinds == 0:
		c.add(CodeRequired, field, 0, "the buyer needs a NIP, an EU VAT number, another identifier or NoID")
	case kinds > 1:
		c.add(CodeConflict, field, 0, "the buyer must have only one of NIP, EU VAT number, other identifier and NoID")
	case b.NIP != "":
		id.NIP = ptr(c.nip(field+"/NIP", b.NIP))
	case hasEU:
		id.KodUE = ptr(c.code(field+"/KodUE", b.EUPrefix, euCountryCodes, notEUCode))
		id.NrVatUE = ptr(b.EUVATNumber)
		b.checkEUVATNumber(c, field)
	case hasOther:
		if b.IDCountry != "" {
			id.KodKraju = ptr(c.code(field+"/KodKraju", b.IDCountry, countryCodes, notCountry))
		}
		id.NrID = ptr(c.text(field+"/NrID", 0, b.ID, maxID))
	default:
		id.BrakID = ptr(Tak)
	}
	return id
}

func (b *Buyer) checkEUVATNumber(c *checker, field string) {
	switch {
	case b.EUPrefix == countryPL:
		c.add(CodeInvalid, field+"/KodUE", 0, "a buyer with a Polish number is identified by the NIP")
	case b.EUVATNumber == "":
		c.required(field+"/NrVatUE", 0)
	case !euVATNumberPattern.MatchString(b.EUVATNumber):
		c.add(CodeInvalid, field+"/NrVatUE", 0, "must have 1 to 12 digits, capital letters, + or *")
	// A French number may begin with the letters FR. With its prefix it is too long.
	case b.EUPrefix != "" && b.EUPrefix != "FR" && strings.HasPrefix(b.EUVATNumber, b.EUPrefix):
		c.add(CodeInvalid, field+"/NrVatUE", 0, "must not repeat the prefix")
	}
}

func (b *InvoiceBuilder) dateOfSupply(c *checker) *string {
	if b.saleDate.IsZero() || b.saleDate.Format(time.DateOnly) == b.issueDate.Format(time.DateOnly) {
		return nil
	}
	return ptr(c.date("Fa/P_6", b.saleDate, firstDate))
}

func (b *InvoiceBuilder) payment(c *checker) *Platnosc {
	const field = "Fa/Platnosc"
	account := c.optionalText(field+"/RachunekBankowy/NrRB", 0, b.bankAccount, maxBankAccount)
	if b.paymentMethod == "" && b.paymentDue.IsZero() && account == nil {
		return nil
	}

	p := &Platnosc{}
	if !b.paymentDue.IsZero() {
		due := c.date(field+"/TerminPlatnosci/Termin", b.paymentDue, firstDueDate)
		p.TerminPlatnosci = []TerminPlatnosci{{Termin: &due}}
	}
	switch b.paymentMethod {
	case "":
	case PlatnoscGotowka, PlatnoscKarta, PlatnoscBon, PlatnoscCzek, PlatnoscKredyt, PlatnoscPrzelew, PlatnoscMobilna:
		p.FormaPlatnosci = ptr(b.paymentMethod)
	default:
		c.add(CodeInvalid, field+"/FormaPlatnosci", 0, "must be a number from 1 to 7")
	}
	if account != nil {
		if utf8.RuneCountInString(*account) < minBankAccount {
			c.add(CodeInvalid, field+"/RachunekBankowy/NrRB", 0, "must have at least 10 characters")
		}
		p.RachunekBankowy = []RachunekBankowy{{NrRB: *account}}
	}
	return p
}

// -------------------------------------------------------------------------
// Corrections
// -------------------------------------------------------------------------

func (b *InvoiceBuilder) addCorrection(c *checker, fa *Fa) {
	const field = "Fa/DaneFaKorygowanej"
	switch b.invoiceType {
	case RodzajVAT:
		if b.correction != nil {
			c.add(CodeConflict, field, 0, "only an invoice of type KOR corrects another one")
		}
		return
	case RodzajKOR:
	case RodzajZAL, RodzajROZ, RodzajUPR, RodzajKORZAL, RodzajKORROZ:
		c.add(CodeUnsupported, "Fa/RodzajFaktury", 0, "only the types VAT and KOR are supported")
		return
	default:
		c.add(CodeInvalid, "Fa/RodzajFaktury", 0, "is not an invoice type of the schema")
		return
	}

	original := b.correction
	if original == nil {
		c.add(CodeRequired, field, 0, "a correction needs the invoice that it corrects")
		return
	}
	fa.PrzyczynaKorekty = c.optionalText("Fa/PrzyczynaKorekty", 0, original.Reason, maxText)
	switch original.Type {
	case "":
	case KorektaDataPierwotna, KorektaDataKorekty, KorektaDataInna:
		fa.TypKorekty = ptr(original.Type)
	default:
		c.add(CodeInvalid, "Fa/TypKorekty", 0, "must be 1, 2 or 3")
	}
	data := DaneFaKorygowanej{
		DataWystFaKorygowanej: c.date(field+"/DataWystFaKorygowanej", original.IssueDate, firstDate),
		NrFaKorygowanej:       c.text(field+"/NrFaKorygowanej", 0, original.Number, maxText),
	}
	switch {
	case original.OutsideKSeF && original.KSeFNumber != "":
		c.add(CodeConflict, field+"/NrKSeFN", 0, "an invoice issued outside KSeF has no KSeF number")
	case original.OutsideKSeF:
		data.NrKSeFN = ptr(Tak)
	case original.KSeFNumber == "":
		c.add(CodeRequired, field+"/NrKSeFFaKorygowanej", 0, "is required, unless issued outside KSeF")
	case !ksefNumberPattern.MatchString(original.KSeFNumber):
		c.add(CodeInvalid, field+"/NrKSeFFaKorygowanej", 0, "is not a KSeF number")
	default:
		data.NrKSeF, data.NrKSeFFaKorygowanej = ptr(Tak), ptr(original.KSeFNumber)
	}
	fa.DaneFaKorygowanej = []DaneFaKorygowanej{data}
}

// -------------------------------------------------------------------------
// Lines
// -------------------------------------------------------------------------

// checkedLines are the lines of an invoice with their parsed values.
type checkedLines struct {
	invoice       []FaWiersz
	tax           []taxLine // in the same order
	before, after []taxLine
	// ratesKnown is false if a rate is missing or not supported. complete is false if
	// that is true of any value that the totals need.
	ratesKnown, complete bool
}

// hasRate reports whether a line has one of the rates after a correction or, on
// other invoices, at all.
func (l *checkedLines) hasRate(codes ...string) bool {
	return slices.ContainsFunc(l.invoice, func(w FaWiersz) bool {
		return w.StanPrzed == nil && slices.Contains(codes, *w.P_12)
	})
}

func (l *checkedLines) haveAnnex15() bool {
	return slices.ContainsFunc(l.invoice, func(w FaWiersz) bool { return w.P_12_Zal_15 != nil })
}

func (l *checkedLines) haveVAT() bool {
	return slices.ContainsFunc(l.tax, func(line taxLine) bool { return line.rate.percent > 0 })
}

func (b *InvoiceBuilder) checkLines(c *checker) *checkedLines {
	const field = "Fa/FaWiersz"
	lines := &checkedLines{ratesKnown: true, complete: true}
	switch {
	case len(b.lines) == 0:
		c.add(CodeRequired, field, 0, "at least one line is required")
		lines.complete, lines.ratesKnown = false, false
	case len(b.lines) > maxLines:
		c.add(CodeInvalid, field, 0, "the schema allows at most 10000 lines")
		lines.complete, lines.ratesKnown = false, false
		return lines
	}

	for i, line := range b.lines {
		number := i + 1
		w := FaWiersz{
			NrWierszaFa: uint32(number),
			P_7:         ptr(c.text(field+"/P_7", number, line.Description, maxLongText)),
			P_8A:        c.optionalText(field+"/P_8A", number, line.Unit, maxText),
			P_12:        ptr(line.VATRate),
		}
		if line.Annex15 {
			w.P_12_Zal_15 = ptr(Tak)
		}
		if line.before {
			w.StanPrzed = ptr(Tak)
			if b.invoiceType == RodzajVAT {
				c.add(CodeConflict, field+"/StanPrzed", number, "only an invoice of type KOR corrects lines")
			}
		}
		tax := taxLine{net: line.checkAmounts(c, field, number, &w)}
		var known bool
		if tax.rate, known = lookupRate(line.VATRate); !known {
			line.reportRate(c, field+"/P_12", number)
		}
		lines.ratesKnown = lines.ratesKnown && known
		lines.complete = lines.complete && known && tax.net != nil
		lines.invoice, lines.tax = append(lines.invoice, w), append(lines.tax, tax)
		if line.before {
			lines.before = append(lines.before, tax)
		} else {
			lines.after = append(lines.after, tax)
		}
	}
	return lines
}

func (line *builderLine) reportRate(c *checker, field string, number int) {
	switch line.VATRate {
	case "":
		c.required(field, number)
	case Stawka4, Stawka3:
		c.add(CodeUnsupported, field, number, "the rates 4 and 3 (flat rate for taxis, P_13_4) are not supported")
	default:
		c.add(CodeInvalid, field, number, "is not a VAT rate of the schema")
	}
}

// checkAmounts copies quantity, price, discount and net value to w and returns
// the net value, or nil if it is missing or invalid.
func (line *builderLine) checkAmounts(c *checker, field string, number int, w *FaWiersz) *big.Rat {
	const noGross = "gross prices (art. 106e ust. 7 and 8) are not supported"
	switch {
	case line.UnitGrossPrice != "":
		c.add(CodeUnsupported, field+"/P_9B", number, noGross)
		return nil
	case line.GrossValue != "":
		c.add(CodeUnsupported, field+"/P_11A", number, noGross)
		return nil
	}

	quantity := c.decimal(field+"/P_8B", number, line.Quantity, quantityPattern)
	price := c.decimal(field+"/P_9A", number, line.UnitNetPrice, pricePattern)
	discount := c.decimal(field+"/P_10", number, line.Discount, pricePattern)
	net := c.decimal(field+"/P_11", number, line.NetValue, amountPattern)
	if line.NetValue == "" {
		c.required(field+"/P_11", number)
	}
	w.P_8B, w.P_9A = given(line.Quantity), given(line.UnitNetPrice)
	w.P_10, w.P_11 = given(line.Discount), given(line.NetValue)

	if line.before || quantity == nil || price == nil || net == nil || discount == nil && line.Discount != "" {
		return net
	}
	computed := new(big.Rat).Mul(quantity, price)
	if discount != nil {
		computed.Sub(computed, discount)
	}
	if computed = round(computed); computed.Cmp(net) != 0 {
		c.errs = append(c.errs, FieldError{
			Code: CodeMismatch, Field: field + "/P_11", Line: number,
			Given: line.NetValue, Computed: formatAmount(computed),
			Message: "differs from quantity × unit price − discount",
		})
	}
	return net
}

// given returns nil for a value that is missing.
func given(s string) *string {
	if s == "" {
		return nil
	}
	return ptr(s)
}

// invoiceLines returns the lines with the values that depend on other data.
func (l *checkedLines) invoiceLines(b *InvoiceBuilder, exchangeRate *big.Rat) []FaWiersz {
	for i, tax := range l.tax {
		if tax.rate.percent == 0 || tax.net == nil {
			continue
		}
		if b.vatPerLine {
			l.invoice[i].P_11Vat = ptr(formatAmount(tax.vat()))
		}
		if exchangeRate != nil {
			l.invoice[i].KursWaluty = ptr(b.exchangeRate)
		}
	}
	return l.invoice
}

// -------------------------------------------------------------------------
// Exchange rate, annotations and totals
// -------------------------------------------------------------------------

func (b *InvoiceBuilder) checkExchangeRate(c *checker, lines *checkedLines) *big.Rat {
	const field = "Fa/FaWiersz/KursWaluty"
	switch {
	case b.currency == currencyPLN && b.exchangeRate != "":
		c.add(CodeConflict, field, 0, "an invoice in PLN has no exchange rate")
		return nil
	case b.currency != currencyPLN && b.exchangeRate == "" && lines.haveVAT():
		c.add(CodeRequired, field, 0, "is required for Polish VAT on an invoice in a foreign currency")
	}
	rate := c.decimal(field, 0, b.exchangeRate, quantityPattern)
	if rate != nil && rate.Sign() <= 0 {
		c.add(CodeInvalid, field, 0, "must be greater than 0")
	}
	return rate
}

func (b *InvoiceBuilder) annotations(c *checker, lines *checkedLines) Adnotacje {
	a := Adnotacje{
		P_16: yesOrNo(b.cashMethod), P_17: yesOrNo(b.selfBilling),
		P_18: Nie, P_18A: yesOrNo(b.splitPayment), P_23: Nie,
		Zwolnienie:           b.exemptionAnnotation(c, lines),
		NoweSrodkiTransportu: NoweSrodkiTransportu{P_22N: ptr(Tak)},
		PMarzy:               PMarzy{P_PMarzyN: ptr(Tak)},
	}
	if b.isReverseCharge(c, lines) {
		a.P_18 = Tak
	}
	return a
}

func yesOrNo(yes bool) string {
	if yes {
		return Tak
	}
	return Nie
}

func (b *InvoiceBuilder) exemptionAnnotation(c *checker, lines *checkedLines) Zwolnienie {
	const field = "Fa/Adnotacje/Zwolnienie"
	z := Zwolnienie{
		P_19:  ptr(Tak),
		P_19A: c.optionalText(field+"/P_19A", 0, b.exemption.Act, maxText),
		P_19B: c.optionalText(field+"/P_19B", 0, b.exemption.Directive, maxText),
		P_19C: c.optionalText(field+"/P_19C", 0, b.exemption.Other, maxText),
	}
	bases := 0
	for _, basis := range []*string{z.P_19A, z.P_19B, z.P_19C} {
		if basis != nil {
			bases++
		}
	}
	isExempt := lines.hasRate(StawkaZW)
	switch {
	case bases > 1:
		c.add(CodeConflict, field, 0, "only one legal basis can be given")
	case isExempt && bases == 0:
		c.add(CodeRequired, field, 0, "the legal basis is required for lines with the rate zw")
	case !isExempt && bases > 0 && lines.ratesKnown:
		c.add(CodeConflict, field, 0, "no line has the rate zw")
	}
	if !isExempt {
		return Zwolnienie{P_19N: ptr(Tak)}
	}
	return z
}

func (b *InvoiceBuilder) isReverseCharge(c *checker, lines *checkedLines) bool {
	const field = "Fa/Adnotacje/P_18"
	decision := b.reverseCharge
	switch {
	case lines.hasRate(StawkaOO, StawkaNPII):
		if decision != nil && !*decision {
			c.add(CodeConflict, field, 0, "lines with the rate oo or np II are always under the reverse charge")
		}
		return true
	case lines.hasRate(StawkaNPI):
		if decision == nil {
			c.add(CodeRequired, field, 0, "the rate np I needs a decision whether the buyer accounts for the VAT")
			return false
		}
		return *decision
	case decision != nil && *decision && lines.ratesKnown:
		c.add(CodeConflict, field, 0, "no line has the rate oo, np I or np II")
	}
	return false
}

// splitPaymentLimit is the P_15 in PLN above which an invoice with goods or
// services of annex 15 needs the split payment.
const splitPaymentLimit = 15000

func (b *InvoiceBuilder) checkSplitPayment(c *checker, lines *checkedLines, gross *big.Rat) {
	// The limit is in PLN, and P_15 of a correction is only a difference.
	if b.splitPayment || b.invoiceType != RodzajVAT || b.currency != currencyPLN || !lines.haveAnnex15() {
		return
	}
	if gross.Cmp(big.NewRat(splitPaymentLimit, 1)) > 0 {
		c.add(CodeRequired, "Fa/Adnotacje/P_18A", 0,
			"split payment is required above 15000.00 PLN with goods or services of annex 15")
	}
}

// addTotals sets P_13_x, P_14_x and P_15 and returns the sums of P_13_x and of
// P_14_x, and P_15. P_15 is the sum of what is printed.
func (b *InvoiceBuilder) addTotals(
	c *checker, fa *Fa, lines *checkedLines, exchangeRate *big.Rat,
) (net, vat, gross *big.Rat) {
	totals := summarize(lines.after, b.vatPerLine, exchangeRate)
	subtract(totals, summarize(lines.before, b.vatPerLine, exchangeRate))

	printed := func(name string, x *big.Rat) string {
		s := formatAmount(x)
		if !amountPattern.MatchString(s) {
			c.add(CodeInvalid, "Fa/"+name, 0, "the total has more digits than the schema allows")
		}
		return s
	}
	net, vat = new(big.Rat), new(big.Rat)
	for _, field := range summaryFields(fa) {
		sum, ok := totals[field.name]
		if !ok {
			continue
		}
		*field.net = ptr(printed(field.name, sum.net))
		net.Add(net, sum.net)
		if field.vat == nil {
			continue
		}
		*field.vat = ptr(printed(field.vatName(), sum.vat))
		vat.Add(vat, sum.vat)
		if exchangeRate != nil {
			*field.vatPLN = ptr(printed(field.vatName()+"W", sum.vatPLN))
		}
	}
	gross = new(big.Rat).Add(net, vat)
	fa.P_15 = printed("P_15", gross)
	return net, vat, gross
}

// compareTotal compares an expected total with the computed one, which is nil if
// it is not known.
func (c *checker) compareTotal(field, expected string, computed *big.Rat) {
	total := c.decimal(field, 0, expected, amountPattern)
	if total != nil && computed != nil && total.Cmp(computed) != 0 {
		c.errs = append(c.errs, FieldError{
			Code: CodeMismatch, Field: field, Given: expected, Computed: formatAmount(computed),
			Message: "differs from the computed total",
		})
	}
}
