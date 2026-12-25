package fa3

import "time"

// InvoiceBuilder builds invoices of the types VAT and KOR. Set the data with the
// chained methods, then call [InvoiceBuilder.Build] or [InvoiceBuilder.BuildXML].
// Nothing is checked before that; then all problems are reported at once, in a
// [*ValidationError].
//
// The builder does not support advance payment and settlement invoices, gross
// prices (art. 106e ust. 7 and 8), the flat rate for taxis, margin schemes, OSS
// and corrections of seller or buyer data. It always states that the invoice is
// not a triangular transaction (P_23) or a supply of new means of transport
// (P_22N). If one of these applies, change the result of Build before passing it
// to [MarshalXML]. Split payment, the cash method and self-billing are "no" unless
// they are set.
type InvoiceBuilder struct {
	invoiceType string

	sellerName, sellerNIP, sellerEUPrefix string
	sellerAddress                         Adres
	buyer                                 Buyer

	number              string
	issueDate, saleDate time.Time

	paymentMethod string
	paymentDue    time.Time
	bankAccount   string

	currency, exchangeRate string
	vatPerLine             bool
	exemption              Exemption
	reverseCharge          *bool
	splitPayment           bool
	cashMethod             bool
	selfBilling            bool
	correction             *CorrectedInvoice
	lines                  []builderLine
	expected               Totals
}

type builderLine struct {
	LineItem
	before bool // state before a correction
}

// LineItem is an invoice line (FaWiersz). Amounts are decimal strings in the
// format of the schema: a point before the decimal places, no thousands
// separators, no leading zeros, plus sign or spaces. They are printed as given.
type LineItem struct {
	// Description is the name of the goods or services (P_7), required.
	Description string
	// Unit is the unit of measurement (P_8A), for example "szt." or "godz.".
	Unit string
	// Quantity is the number of units (P_8B), up to 6 decimal places.
	Quantity string
	// UnitNetPrice is the price of a unit without VAT (P_9A), up to 8 decimal places.
	UnitNetPrice string
	// Discount is the amount by which the whole line, not each unit, is reduced, if
	// UnitNetPrice does not include it yet (P_10), up to 8 decimal places.
	Discount string
	// NetValue is the value of the line without VAT (P_11), up to 2 decimal places,
	// required. If Quantity and UnitNetPrice are set, it must be their product less
	// the Discount, rounded to 2 decimal places, half away from zero.
	NetValue string
	// VATRate is the rate (P_12), one of the Stawka constants, required.
	VATRate string
	// Annex15 marks goods and services listed in annex 15 of the VAT Act
	// (P_12_Zal_15). The builder does not recognize them. With such a line an invoice
	// may need [InvoiceBuilder.SetSplitPayment].
	Annex15 bool

	// UnitGrossPrice (P_9B) and GrossValue (P_11A) are not supported yet: Build
	// returns a [CodeUnsupported] if one of them is set.
	UnitGrossPrice, GrossValue string
}

// Buyer is the buyer (Podmiot2). Name, address and exactly one kind of
// identifier are required.
type Buyer struct {
	Name    string
	Address Adres

	// NIP is the Polish tax number, 10 digits.
	NIP string
	// EUPrefix and EUVATNumber are the EU VAT number of a buyer from another country,
	// for example "DE" and "123456789".
	EUPrefix, EUVATNumber string
	// ID is any other tax number, IDCountry the country that issued it. The country
	// may be empty.
	IDCountry, ID string
	// NoID states that the buyer has no tax number, or that it is not to appear on
	// the invoice (BrakID).
	NoID bool

	// JST states that the invoice concerns a subunit of a local government unit. To
	// give the subunit access to the invoice, add a [Podmiot3] with role 8 to the
	// result of [InvoiceBuilder.Build].
	JST bool
	// GV states that the invoice concerns a member of a VAT group. To give the member
	// access to the invoice, add a [Podmiot3] with role 10.
	GV bool
}

// Exemption is the legal basis of exempt supplies. Exactly one field must be
// set, with up to 256 characters.
type Exemption struct {
	// Act is a provision of the VAT Act or of an act issued under it (P_19A), for
	// example "art. 43 ust. 1 pkt 37 ustawy o VAT".
	Act string
	// Directive is a provision of directive 2006/112/EC (P_19B).
	Directive string
	// Other is any other legal basis (P_19C).
	Other string
}

// CorrectedInvoice describes the invoice that a correction refers to, and the
// correction itself.
type CorrectedInvoice struct {
	// Number is the number of the original (P_2), required.
	Number string
	// IssueDate is the issue date of the original (P_1), required.
	IssueDate time.Time
	// KSeFNumber is the KSeF number of the original. Either KSeFNumber or OutsideKSeF
	// is required.
	KSeFNumber string
	// OutsideKSeF states that the original was not issued in KSeF.
	OutsideKSeF bool
	// Reason is why the invoice is corrected (PrzyczynaKorekty), optional.
	Reason string
	// Type is when the correction takes effect in the VAT records (TypKorekty), one
	// of the Korekta constants, optional. The builder does not choose one.
	Type string
}

// Totals are the totals of an invoice in its currency, as decimal strings.
type Totals struct {
	// Net is the sum of all P_13 fields.
	Net string
	// VAT is the sum of all P_14 fields in the currency of the invoice.
	VAT string
	// Gross is P_15.
	Gross string
}

// NewInvoiceBuilder returns a builder for an invoice of type VAT in PLN.
func NewInvoiceBuilder() *InvoiceBuilder {
	return &InvoiceBuilder{invoiceType: RodzajVAT, currency: currencyPLN}
}

const currencyPLN = "PLN"

// SetInvoiceType sets the invoice type, one of the Rodzaj constants. Build
// supports [RodzajVAT], which is the default, and [RodzajKOR], which
// [InvoiceBuilder.CorrectInvoice] sets.
func (b *InvoiceBuilder) SetInvoiceType(rodzaj string) *InvoiceBuilder {
	b.invoiceType = rodzaj
	return b
}

// SetSeller sets the seller (Podmiot1).
func (b *InvoiceBuilder) SetSeller(name, nip string, address Adres) *InvoiceBuilder {
	b.sellerName, b.sellerNIP, b.sellerAddress = name, nip, address
	return b
}

// SetSellerEUPrefix sets the EU VAT prefix of the seller (PrefiksPodatnika),
// "PL" as a rule. The schema has it for the supplies of art. 97 ust. 10 pkt 2
// and 3. The builder does not decide whether an invoice needs it.
func (b *InvoiceBuilder) SetSellerEUPrefix(prefix string) *InvoiceBuilder {
	b.sellerEUPrefix = prefix
	return b
}

// SetBuyer sets the buyer (Podmiot2).
func (b *InvoiceBuilder) SetBuyer(buyer Buyer) *InvoiceBuilder {
	b.buyer = buyer
	return b
}

// SetInvoiceNumber sets the invoice number (P_2).
func (b *InvoiceBuilder) SetInvoiceNumber(number string) *InvoiceBuilder {
	b.number = number
	return b
}

// SetDates sets the issue date (P_1) and the date of supply (P_6). Only the
// calendar dates count, in the location of each time. P_6 is left out if both
// are the same day, as the schema requires, or if sale is the zero time.
func (b *InvoiceBuilder) SetDates(issue, sale time.Time) *InvoiceBuilder {
	b.issueDate, b.saleDate = issue, sale
	return b
}

// SetPayment sets the payment method, one of the Platnosc constants, the due
// date and the bank account of the seller. Zero values are left out.
func (b *InvoiceBuilder) SetPayment(method string, dueDate time.Time, bankAccount string) *InvoiceBuilder {
	b.paymentMethod, b.paymentDue, b.bankAccount = method, dueDate, bankAccount
	return b
}

// SetCurrency sets the ISO 4217 code of the currency. The default is PLN.
func (b *InvoiceBuilder) SetCurrency(code string) *InvoiceBuilder {
	b.currency = code
	return b
}

// SetExchangeRate sets how many PLN one unit of the invoice currency is worth,
// with up to 6 decimal places. It is required if an invoice in a foreign
// currency has Polish VAT, and used to convert the VAT of each summary field
// (P_14_1W, P_14_2W and P_14_3W). It is printed on the lines with VAT only
// (KursWaluty). A correction uses the same rate for the states before and after.
func (b *InvoiceBuilder) SetExchangeRate(rate string) *InvoiceBuilder {
	b.exchangeRate = rate
	return b
}

// SetVATPerLine chooses how VAT is computed: by default from the sum of the net
// values of each rate; if perLine is true, for each line and then added up
// (art. 106e ust. 10). A correction has to use the method of the original.
func (b *InvoiceBuilder) SetVATPerLine(perLine bool) *InvoiceBuilder {
	b.vatPerLine = perLine
	return b
}

// SetExemption sets the legal basis of the lines with the rate [StawkaZW]. It is
// required if there is one, and refused otherwise.
func (b *InvoiceBuilder) SetExemption(exemption Exemption) *InvoiceBuilder {
	b.exemption = exemption
	return b
}

// SetReverseCharge decides whether the invoice says that the buyer accounts for
// the VAT (P_18). It is required if there are lines with the rate [StawkaNPI],
// but none with [StawkaOO] or [StawkaNPII], which always mean reverse charge.
func (b *InvoiceBuilder) SetReverseCharge(reverseCharge bool) *InvoiceBuilder {
	b.reverseCharge = &reverseCharge
	return b
}

// SetSplitPayment sets whether the invoice is under the mandatory split payment
// (P_18A, "mechanizm podzielonej płatności"). The default is no. It is allowed
// without a line of annex 15, too.
//
// On an invoice of type VAT in PLN it is required if P_15 is above 15000.00 and
// at least one line has [LineItem.Annex15]. Without it, or with false, Build
// returns a [CodeRequired]. The schema limits this to supplies to taxable
// persons, but the builder cannot tell whether the buyer is one, so it does not
// make an exception.
//
// In these cases the builder checks nothing and the caller has to decide:
//   - In a foreign currency, because the limit is the equivalent of 15000 PLN, and
//     the builder does not convert P_15.
//   - On a correction, because its P_15 is only the difference to the original.
func (b *InvoiceBuilder) SetSplitPayment(splitPayment bool) *InvoiceBuilder {
	b.splitPayment = splitPayment
	return b
}

// SetCashMethod sets whether the invoice is under the cash method (P_16, "metoda
// kasowa"), that is, art. 19a ust. 5 pkt 1 or art. 21 ust. 1 applies. The default
// is no.
func (b *InvoiceBuilder) SetCashMethod(cashMethod bool) *InvoiceBuilder {
	b.cashMethod = cashMethod
	return b
}

// SetSelfBilling sets whether the buyer issues the invoice in the name of the
// seller (P_17, "samofakturowanie", art. 106d ust. 1). The default is no. Seller
// and buyer keep their roles in [InvoiceBuilder.SetSeller] and
// [InvoiceBuilder.SetBuyer].
//
// KSeF refuses such an invoice in a session of the seller. The buyer has to send
// it, and needs the permission SelfInvoicing of the seller in KSeF.
func (b *InvoiceBuilder) SetSelfBilling(selfBilling bool) *InvoiceBuilder {
	b.selfBilling = selfBilling
	return b
}

// CorrectInvoice turns the invoice into a correction (KOR) of original. All
// data describe the state after the correction, except the lines before it and
// the totals: P_13_x, P_14_x and P_15 are the differences between both states.
//
// VAT is rounded once per rate, so the difference is only right to the last
// grosz if all lines of the original with the affected rates are listed. Pass
// lines that do not change to [InvoiceBuilder.CorrectItem], too, with the same
// state before and after.
func (b *InvoiceBuilder) CorrectInvoice(original CorrectedInvoice) *InvoiceBuilder {
	b.invoiceType, b.correction = RodzajKOR, &original
	return b
}

// AddItem adds a line. On a correction it is a line that the original did not
// have.
func (b *InvoiceBuilder) AddItem(item LineItem) *InvoiceBuilder {
	b.lines = append(b.lines, builderLine{LineItem: item})
	return b
}

// CorrectItem adds two lines to a correction: the state before it (StanPrzed)
// and the state after it. For a line that is canceled, after has the quantity
// and net value 0.
//
// The net value before the correction need not match quantity and price, because
// that may be the mistake.
func (b *InvoiceBuilder) CorrectItem(before, after LineItem) *InvoiceBuilder {
	b.lines = append(b.lines, builderLine{before, true}, builderLine{after, false})
	return b
}

// ExpectTotals makes Build fail with a [CodeMismatch] if the computed totals
// differ from the given ones. Empty strings are not compared. The totals of a
// correction are differences.
func (b *InvoiceBuilder) ExpectTotals(totals Totals) *InvoiceBuilder {
	b.expected = totals
	return b
}

// Build checks the invoice and computes its totals. If anything is wrong, the
// error is a [*ValidationError] with all problems.
func (b *InvoiceBuilder) Build() (*Faktura, error) {
	return b.assemble(time.Now())
}

// BuildXML is [InvoiceBuilder.Build] followed by [MarshalXML].
func (b *InvoiceBuilder) BuildXML() ([]byte, error) {
	f, err := b.Build()
	if err != nil {
		return nil, err
	}
	return MarshalXML(f)
}

func ptr(s string) *string { return &s }
