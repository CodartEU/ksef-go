package fa3

import (
	"slices"
	"testing"
	"time"
)

// The invoices in this file cover everything the builder supports. Two tests
// use them: TestBuildXML_SupportedInvoices checks their content and validates
// them against the schema, TestIntegration_KSeFAcceptsInvoices sends them to KSeF.

const (
	testSellerNIP = "9990000014"
	testBuyerNIP  = "9990000020"
)

func testAddress() Adres {
	return Adres{KodKraju: "PL", AdresL1: "ul. Testowa 1", AdresL2: ptr("00-001 Warszawa")}
}

func testBuyer() Buyer {
	return Buyer{Name: "Nabywca Testowy S.A.", Address: testAddress(), NIP: testBuyerNIP}
}

func testBuyerEU() Buyer {
	return Buyer{
		Name:     "Käufer GmbH",
		Address:  Adres{KodKraju: "DE", AdresL1: "Teststraße 1, 10115 Berlin"},
		EUPrefix: "DE", EUVATNumber: "999999999",
	}
}

// newTestInvoice returns an invoice that is complete but for its lines.
func newTestInvoice(sellerNIP, number string, day time.Time) *InvoiceBuilder {
	return NewInvoiceBuilder().
		SetSeller("Sprzedawca Testowy Sp. z o.o.", sellerNIP, testAddress()).
		SetBuyer(testBuyer()).
		SetInvoiceNumber(number).
		SetDates(day, day)
}

func testInvoice(items ...LineItem) *InvoiceBuilder {
	b := newTestInvoice(testSellerNIP, "FV/1", time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC))
	for _, item := range items {
		b.AddItem(item)
	}
	return b
}

func testCorrection() CorrectedInvoice {
	return CorrectedInvoice{
		Number:     "FV/0",
		IssueDate:  time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		KSeFNumber: "9990000014-20260301-0123456789AB-CD",
	}
}

func item(net, rate string) LineItem {
	return LineItem{Description: "Usługa testowa", NetValue: net, VATRate: rate}
}

// priced is a line with quantity and price.
func priced(quantity, price, net, rate string) LineItem {
	i := item(net, rate)
	i.Unit, i.Quantity, i.UnitNetPrice = "szt.", quantity, price
	return i
}

// annex15 marks a line as goods or services of annex 15 of the VAT Act.
func annex15(i LineItem) LineItem {
	i.Annex15 = true
	return i
}

func mustBuildXML(t *testing.T, b *InvoiceBuilder) []byte {
	t.Helper()
	doc, err := b.BuildXML()
	if err != nil {
		t.Fatalf("BuildXML: %v", err)
	}
	return doc
}

// invoiceCase is a supported kind of invoice.
type invoiceCase struct {
	name string
	// setup completes newTestInvoice, but not with lines.
	setup func(b *InvoiceBuilder)
	items []LineItem
	// correct is set for corrections. items are then the lines of the original.
	correct func(b *InvoiceBuilder)
	// want has the expected elements; "" means that the element must be missing.
	want map[string]string
}

// build returns the invoice, or the correction if there is one.
func (c *invoiceCase) build(b *InvoiceBuilder, original CorrectedInvoice) *InvoiceBuilder {
	if c.setup != nil {
		c.setup(b)
	}
	if c.correct != nil {
		c.correct(b.CorrectInvoice(original))
		return b
	}
	return c.addItems(b)
}

// buildOriginal returns the invoice that the case corrects.
func (c *invoiceCase) buildOriginal(b *InvoiceBuilder) *InvoiceBuilder {
	if c.setup != nil {
		c.setup(b)
	}
	return c.addItems(b)
}

func (c *invoiceCase) addItems(b *InvoiceBuilder) *InvoiceBuilder {
	for _, i := range c.items {
		b.AddItem(i)
	}
	return b
}

func supportedInvoices() []invoiceCase {
	return slices.Concat(
		taxedInvoices(), untaxedInvoices(), otherInvoices(),
		annotatedInvoices(), selfBilledInvoices(), supportedCorrections(),
	)
}

// taxedInvoices are in PLN and have VAT.
func taxedInvoices() []invoiceCase {
	return []invoiceCase{
		{
			name:  "rates 23, 8 and 5",
			items: []LineItem{item("0.02", "23"), item("0.05", "8"), item("0.09", "5")},
			want: map[string]string{
				"RodzajFaktury": "VAT", "KodWaluty": "PLN",
				"P_13_1": "0.02", "P_14_1": "0.00", "P_14_1W": "",
				"P_13_2": "0.05", "P_14_2": "0.00", "P_14_2W": "",
				"P_13_3": "0.09", "P_14_3": "0.00", "P_14_3W": "",
				"P_13_6_1": "", "P_13_7": "", "P_13_8": "", "P_13_9": "", "P_13_10": "",
				"P_15": "0.16", "P_18": "2", "P_19": "", "P_19N": "1", "P_11Vat": "", "KursWaluty": "",
			},
		},
		{
			name:  "rates 22 and 7 share the fields of 23 and 8",
			items: []LineItem{item("100", "23"), item("100", "22"), item("100", "8"), item("100", "7")},
			want: map[string]string{
				"P_13_1": "200.00", "P_14_1": "45.00", "P_13_2": "200.00", "P_14_2": "15.00", "P_15": "460.00",
			},
		},
		{
			name:  "VAT from the sum of the lines",
			items: []LineItem{item("0.03", "23"), item("0.03", "23"), item("0.03", "23")},
			want:  map[string]string{"P_13_1": "0.09", "P_14_1": "0.02", "P_15": "0.11"},
		},
		{
			name:  "VAT per line",
			setup: func(b *InvoiceBuilder) { b.SetVATPerLine(true) },
			items: []LineItem{item("0.03", "23"), item("0.03", "23"), item("0.03", "23"), item("0.03", "0 KR")},
			want:  map[string]string{"P_13_1": "0.09", "P_14_1": "0.03", "P_13_6_1": "0.03", "P_15": "0.15"},
		},
		{
			name: "quantity, price and discount",
			setup: func(b *InvoiceBuilder) {
				day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
				b.SetDates(day, day.AddDate(0, 0, -2)).
					SetPayment(PlatnoscPrzelew, day.AddDate(0, 0, 14), "PL61109010140000071219812874")
			},
			items: []LineItem{{
				Description: "Towar", Unit: "kg", Quantity: "2.5", UnitNetPrice: "10.33333333",
				Discount: "0.83", NetValue: "25.00", VATRate: "23",
			}},
			want: map[string]string{
				"P_1": "2026-03-10", "P_6": "2026-03-08", "Termin": "2026-03-24", "FormaPlatnosci": "6",
				"NrRB": "PL61109010140000071219812874",
				"P_8A": "kg", "P_8B": "2.5", "P_9A": "10.33333333", "P_10": "0.83", "P_11": "25.00", "P_15": "30.75",
			},
		},
	}
}

func untaxedInvoices() []invoiceCase {
	return []invoiceCase{
		{
			name:  "0% domestic",
			items: []LineItem{item("100.00", "0 KR")},
			want:  map[string]string{"P_12": "0 KR", "P_13_6_1": "100.00", "P_15": "100.00", "P_18": "2"},
		},
		{
			name:  "0% intra-Community supply",
			setup: func(b *InvoiceBuilder) { b.SetSellerEUPrefix("PL").SetBuyer(testBuyerEU()) },
			items: []LineItem{item("100.00", "0 WDT")},
			want: map[string]string{
				"PrefiksPodatnika": "PL", "KodUE": "DE", "NrVatUE": "999999999", "BrakID": "", "NrID": "",
				"P_12": "0 WDT", "P_13_6_2": "100.00", "P_15": "100.00", "P_18": "2",
			},
		},
		{
			name: "0% export",
			setup: func(b *InvoiceBuilder) {
				b.SetBuyer(Buyer{
					Name: "Buyer Inc.", Address: Adres{KodKraju: "US", AdresL1: "1 Test Street"},
					IDCountry: "US", ID: "99-9999999",
				})
			},
			items: []LineItem{item("100.00", "0 EX")},
			want: map[string]string{
				"NrID": "99-9999999", "NrVatUE": "", "BrakID": "",
				"P_12": "0 EX", "P_13_6_3": "100.00", "P_15": "100.00", "P_18": "2",
			},
		},
		{
			name:  "exempt under the VAT Act",
			setup: func(b *InvoiceBuilder) { b.SetExemption(Exemption{Act: "art. 43 ust. 1 pkt 37 ustawy o VAT"}) },
			items: []LineItem{item("100.00", "zw"), item("100.00", "23")},
			want: map[string]string{
				"P_13_7": "100.00", "P_13_1": "100.00", "P_15": "223.00",
				"P_19": "1", "P_19A": "art. 43 ust. 1 pkt 37 ustawy o VAT", "P_19B": "", "P_19C": "", "P_19N": "",
			},
		},
		{
			name:  "exempt under the directive",
			setup: func(b *InvoiceBuilder) { b.SetExemption(Exemption{Directive: "art. 135 ust. 1 lit. b"}) },
			items: []LineItem{item("100.00", "zw")},
			want: map[string]string{
				"P_13_7": "100.00", "P_15": "100.00",
				"P_19": "1", "P_19A": "", "P_19B": "art. 135 ust. 1 lit. b", "P_19C": "", "P_19N": "",
			},
		},
		{
			name:  "exempt on another legal basis",
			setup: func(b *InvoiceBuilder) { b.SetExemption(Exemption{Other: "umowa międzynarodowa"}) },
			items: []LineItem{item("100.00", "zw")},
			want: map[string]string{
				"P_19": "1", "P_19A": "", "P_19B": "", "P_19C": "umowa międzynarodowa", "P_19N": "",
			},
		},
		{
			name:  "domestic reverse charge",
			items: []LineItem{item("100.00", "oo"), item("50.00", "23")},
			want: map[string]string{
				"P_13_10": "100.00", "P_13_8": "", "P_13_1": "50.00", "P_15": "161.50", "P_18": "1",
			},
		},
		{
			name:  "services under art. 100",
			setup: func(b *InvoiceBuilder) { b.SetSellerEUPrefix("PL").SetBuyer(testBuyerEU()).SetCurrency("EUR") },
			items: []LineItem{item("100.00", "np II")},
			want: map[string]string{
				"P_13_9": "100.00", "P_13_8": "", "P_15": "100.00", "P_18": "1", "KodWaluty": "EUR", "KursWaluty": "",
			},
		},
		{
			name:  "supply abroad, taxed by the buyer",
			setup: func(b *InvoiceBuilder) { b.SetBuyer(testBuyerEU()).SetReverseCharge(true) },
			items: []LineItem{item("100.00", "np I")},
			want:  map[string]string{"P_13_8": "100.00", "P_13_9": "", "P_15": "100.00", "P_18": "1"},
		},
		{
			name:  "supply abroad, not taxed by the buyer",
			setup: func(b *InvoiceBuilder) { b.SetReverseCharge(false) },
			items: []LineItem{item("100.00", "np I")},
			want:  map[string]string{"P_13_8": "100.00", "P_15": "100.00", "P_18": "2"},
		},
	}
}

// otherInvoices are in foreign currencies or have special buyers.
func otherInvoices() []invoiceCase {
	return []invoiceCase{
		{
			name:  "foreign currency",
			setup: func(b *InvoiceBuilder) { b.SetCurrency("EUR").SetExchangeRate("4.2567") },
			items: []LineItem{item("100.00", "23"), item("10.00", "8"), item("10.00", "5")},
			want: map[string]string{
				"KodWaluty": "EUR", "P_13_1": "100.00", "P_14_1": "23.00", "P_14_1W": "97.90",
				"P_14_2": "0.80", "P_14_2W": "3.41", "P_14_3": "0.50", "P_14_3W": "2.13", "P_15": "144.30",
			},
		},
		{
			name:  "foreign currency, exchange rate only where there is VAT",
			setup: func(b *InvoiceBuilder) { b.SetCurrency("USD").SetExchangeRate("3.6").SetReverseCharge(false) },
			items: []LineItem{item("100.00", "np I"), item("100.00", "23")},
			want:  map[string]string{"KursWaluty": "3.6", "P_13_8": "100.00", "P_14_1W": "82.80", "P_15": "223.00"},
		},
		{
			name: "buyer without an identifier",
			setup: func(b *InvoiceBuilder) {
				b.SetBuyer(Buyer{Name: "Jan Testowy", Address: testAddress(), NoID: true})
			},
			items: []LineItem{item("100.00", "23")},
			want:  map[string]string{"BrakID": "1", "NrID": "", "NrVatUE": "", "JST": "2", "GV": "2"},
		},
		{
			name: "local government subunit and VAT group member",
			setup: func(b *InvoiceBuilder) {
				buyer := testBuyer()
				buyer.JST, buyer.GV = true, true
				b.SetBuyer(buyer)
			},
			items: []LineItem{item("100.00", "23")},
			want:  map[string]string{"JST": "1", "GV": "1"},
		},
	}
}

// annotatedInvoices have annotations that the caller sets. Net 12195.12 and
// 12195.13 with 23% VAT are 15000.00 and 15000.01, the last amount that does not
// need split payment and the first one that does.
func annotatedInvoices() []invoiceCase {
	splitPayment := func(b *InvoiceBuilder) { b.SetSplitPayment(true) }
	return []invoiceCase{
		{
			name:  "split payment, annex 15 above 15000.00",
			setup: splitPayment,
			items: []LineItem{annex15(item("12195.13", "23"))},
			want: map[string]string{
				"P_15": "15000.01", "P_12_Zal_15": "1",
				"P_16": "2", "P_17": "2", "P_18": "2", "P_18A": "1", "P_23": "2",
			},
		},
		{
			name:  "no split payment, annex 15 up to 15000.00",
			items: []LineItem{annex15(item("12195.12", "23"))},
			want:  map[string]string{"P_15": "15000.00", "P_12_Zal_15": "1", "P_18A": "2"},
		},
		{
			name:  "no split payment, above 15000.00 without annex 15",
			items: []LineItem{item("12195.13", "23")},
			want:  map[string]string{"P_15": "15000.01", "P_12_Zal_15": "", "P_18A": "2"},
		},
		{
			name:  "split payment without annex 15",
			setup: splitPayment,
			items: []LineItem{item("100.00", "23")},
			want:  map[string]string{"P_15": "123.00", "P_12_Zal_15": "", "P_18A": "1"},
		},
		{
			name:  "no split payment, annex 15 in a foreign currency",
			setup: func(b *InvoiceBuilder) { b.SetCurrency("EUR").SetExchangeRate("4.2567") },
			items: []LineItem{annex15(item("12195.13", "23"))},
			want:  map[string]string{"KodWaluty": "EUR", "P_15": "15000.01", "P_12_Zal_15": "1", "P_18A": "2"},
		},
		{
			name:  "cash method",
			setup: func(b *InvoiceBuilder) { b.SetCashMethod(true) },
			items: []LineItem{item("100.00", "23")},
			want:  map[string]string{"P_16": "1", "P_17": "2", "P_18": "2", "P_18A": "2", "P_23": "2"},
		},
		{
			name:  "correction: no split payment, annex 15 above 15000.00",
			items: []LineItem{item("100.00", "23")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(item("100.00", "23"), item("100.00", "23")).AddItem(annex15(item("12195.13", "23")))
			},
			want: map[string]string{"P_15": "15000.01", "P_12_Zal_15": "1", "P_18A": "2"},
		},
		{
			name:  "correction: split payment, annex 15 on the state before only",
			setup: splitPayment,
			items: []LineItem{annex15(item("12195.13", "23"))},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(annex15(item("12195.13", "23")), item("100.00", "23"))
			},
			want: map[string]string{"P_15": "-14877.01", "P_12_Zal_15": "1", "P_18A": "1"},
		},
	}
}

// selfBilledInvoices are apart because KSeF accepts them only from the buyer.
func selfBilledInvoices() []invoiceCase {
	return []invoiceCase{
		{
			name:  "self-billing",
			setup: func(b *InvoiceBuilder) { b.SetSelfBilling(true) },
			items: []LineItem{item("100.00", "23")},
			want:  map[string]string{"P_16": "2", "P_17": "1", "P_18": "2", "P_18A": "2", "P_23": "2"},
		},
	}
}

func supportedCorrections() []invoiceCase {
	return []invoiceCase{
		{
			name:  "correction: lower price",
			items: []LineItem{priced("10", "100.00", "1000.00", "23")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(priced("10", "100.00", "1000.00", "23"), priced("10", "90.00", "900.00", "23"))
			},
			want: map[string]string{
				"RodzajFaktury": "KOR", "PrzyczynaKorekty": "", "TypKorekty": "", "StanPrzed": "1",
				"P_13_1": "-100.00", "P_14_1": "-23.00", "P_15": "-123.00",
			},
		},
		{
			name:  "correction: higher quantity",
			items: []LineItem{priced("1", "0.02", "0.02", "23")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(priced("1", "0.02", "0.02", "23"), priced("2", "0.02", "0.04", "23"))
			},
			want: map[string]string{"P_13_1": "0.02", "P_14_1": "0.01", "P_15": "0.03"},
		},
		{
			name:  "correction: everything canceled",
			items: []LineItem{priced("1", "100.00", "100.00", "23"), priced("1", "50.00", "50.00", "oo")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(priced("1", "100.00", "100.00", "23"), priced("0", "100.00", "0.00", "23")).
					CorrectItem(priced("1", "50.00", "50.00", "oo"), priced("0", "50.00", "0.00", "oo"))
			},
			want: map[string]string{
				"P_13_1": "-100.00", "P_14_1": "-23.00", "P_13_10": "-50.00", "P_15": "-173.00", "P_18": "1",
			},
		},
		{
			name:  "correction: other rate",
			items: []LineItem{item("100.00", "8")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(item("100.00", "8"), item("100.00", "23"))
			},
			want: map[string]string{
				"P_13_1": "100.00", "P_14_1": "23.00", "P_13_2": "-100.00", "P_14_2": "-8.00", "P_15": "15.00",
			},
		},
		{
			name:  "correction: exempt price",
			setup: func(b *InvoiceBuilder) { b.SetExemption(Exemption{Act: "art. 113 ust. 1 ustawy o VAT"}) },
			items: []LineItem{item("100.00", "zw")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(item("100.00", "zw"), item("80.00", "zw"))
			},
			want: map[string]string{"P_13_7": "-20.00", "P_15": "-20.00", "P_19": "1", "P_19N": ""},
		},
		{
			name:  "correction: line that was forgotten, another unchanged",
			items: []LineItem{item("0.02", "23")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(item("0.02", "23"), item("0.02", "23")).AddItem(item("0.02", "23"))
			},
			want: map[string]string{"P_13_1": "0.02", "P_14_1": "0.01", "P_15": "0.03"},
		},
		{
			name: "correction: foreign currency",
			setup: func(b *InvoiceBuilder) {
				b.SetCurrency("EUR").SetExchangeRate("4.2567")
			},
			items: []LineItem{item("100.00", "23")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(item("100.00", "23"), item("90.00", "23"))
			},
			// 20.70 EUR are 88.11 PLN, 23.00 EUR were 97.90 PLN
			want: map[string]string{"P_13_1": "-10.00", "P_14_1": "-2.30", "P_14_1W": "-9.79", "P_15": "-12.30"},
		},
		{
			name:  "correction: VAT per line",
			setup: func(b *InvoiceBuilder) { b.SetVATPerLine(true) },
			items: []LineItem{item("0.03", "23"), item("0.03", "23")},
			correct: func(b *InvoiceBuilder) {
				b.CorrectItem(item("0.03", "23"), item("0.00", "23")).
					CorrectItem(item("0.03", "23"), item("0.00", "23"))
			},
			want: map[string]string{"P_13_1": "-0.06", "P_14_1": "-0.02", "P_15": "-0.08"},
		},
	}
}

func TestBuildXML_SupportedInvoices(t *testing.T) {
	var docs [][]byte
	for _, tc := range supportedInvoices() {
		t.Run(tc.name, func(t *testing.T) {
			doc := mustBuildXML(t, tc.build(testInvoice(), testCorrection()))
			for name, want := range tc.want {
				wantElement(t, doc, name, want)
			}
			docs = append(docs, doc)
		})
		if tc.correct != nil {
			docs = append(docs, mustBuildXML(t, tc.buildOriginal(testInvoice())))
		}
	}
	checkSchema(t, docs...)
}
