package fa3

import (
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func parseInvoice(t *testing.T, doc []byte) *Faktura {
	t.Helper()
	var f Faktura
	if err := xml.Unmarshal(doc, &f); err != nil {
		t.Fatal(err)
	}
	return &f
}

// wantErrors checks that err reports exactly the given problems, each written
// as "code field" or "code field line".
func wantErrors(t *testing.T, err error, want ...string) {
	t.Helper()
	var invalid *ValidationError
	if err != nil && !errors.As(err, &invalid) {
		t.Fatalf("error is a %T: %v", err, err)
	}
	var got []string
	if invalid != nil {
		for _, e := range invalid.Errors {
			s := fmt.Sprintf("%s %s", e.Code, e.Field)
			if e.Line != 0 {
				s += fmt.Sprintf(" %d", e.Line)
			}
			got = append(got, s)
			if e.Message == "" {
				t.Errorf("%s: no message", s)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("errors:\n  got  %q\n  want %q\n%v", got, want, err)
	}
}

func TestBuild_ReportsAllErrorsAtOnce(t *testing.T) {
	_, err := NewInvoiceBuilder().
		AddItem(item("1.00", "23")).
		AddItem(LineItem{Description: "x", NetValue: "1,00", VATRate: "19"}).
		Build()

	wantErrors(
		t, err,
		"required Podmiot1/DaneIdentyfikacyjne/NIP",
		"required Podmiot1/DaneIdentyfikacyjne/Nazwa",
		"required Podmiot1/Adres/KodKraju",
		"required Podmiot1/Adres/AdresL1",
		"required Podmiot2/DaneIdentyfikacyjne",
		"required Podmiot2/DaneIdentyfikacyjne/Nazwa",
		"required Podmiot2/Adres/KodKraju",
		"required Podmiot2/Adres/AdresL1",
		"required Fa/P_1",
		"required Fa/P_2",
		"invalid Fa/FaWiersz/P_11 2",
		"invalid Fa/FaWiersz/P_12 2",
	)
}

func TestBuild_Amounts(t *testing.T) {
	withNet := func(s string) LineItem { return item(s, "0 KR") }
	withQuantity := func(s string) LineItem { i := item("1", "23"); i.Quantity = s; return i }
	withPrice := func(s string) LineItem { i := item("1", "23"); i.UnitNetPrice = s; return i }
	withDiscount := func(s string) LineItem { i := item("1", "23"); i.Discount = s; return i }
	tests := []struct {
		field string
		item  func(string) LineItem
		good  []string
		bad   []string
	}{
		{"P_11", withNet, []string{"0", "-0.5", "9999999999999999.99"}, []string{"1.234", "99999999999999999"}},
		{"P_8B", withQuantity, []string{"0.000001", "-3", "9999999999999999.999999"}, []string{"0.0000001"}},
		{
			"P_9A", withPrice,
			[]string{"0.00000001", "99999999999999.99999999"},
			[]string{"0.000000001", "999999999999999"},
		},
		{"P_10", withDiscount, []string{"0.00000001", "-1"}, []string{"0.000000001"}},
	}
	alwaysBad := []string{
		"1234,50", "1 000.00", "+1", "01.00", ".50", "1.", "1e3", "0x1", "1/2", "Inf", "NaN", "--1",
		" 1", "1\n", "\u0661",
	}
	for _, tc := range tests {
		var docs [][]byte
		for _, s := range tc.good {
			doc, err := testInvoice(tc.item(s)).BuildXML()
			wantErrors(t, err)
			docs = append(docs, doc)
		}
		checkSchema(t, docs...)
		for _, s := range append(tc.bad, alwaysBad...) {
			t.Run(tc.field+" "+s, func(t *testing.T) {
				_, err := testInvoice(tc.item(s)).Build()
				wantErrors(t, err, "invalid Fa/FaWiersz/"+tc.field+" 1")
			})
		}
	}
}

func TestBuild_TotalTooLargeForTheSchema(t *testing.T) {
	_, err := testInvoice(item("9999999999999999.99", "zw"), item("1.00", "zw")).
		SetExemption(Exemption{Act: "art. 43"}).Build()
	wantErrors(t, err, "invalid Fa/P_13_7", "invalid Fa/P_15")
}

func TestBuild_NetValueMustMatchPriceAndQuantity(t *testing.T) {
	line := func(quantity, price, discount, net string) LineItem {
		i := priced(quantity, price, net, "23")
		i.Discount = discount
		return i
	}
	for _, good := range []LineItem{
		line("3", "0.335", "", "1.01"), // 1.005
		line("3", "10.00", "1.50", "28.50"),
		line("3", "10.00", "1.50", "28.5"),
		line("-3", "0.335", "", "-1.01"),
		line("", "10.00", "1.50", "7.00"),
		line("3", "", "1.50", "7.00"),
	} {
		if _, err := testInvoice(good).Build(); err != nil {
			t.Errorf("%+v: %v", good, err)
		}
	}

	_, err := testInvoice(item("1.00", "23"), line("3", "10.00", "1.50", "30.00")).Build()
	wantErrors(t, err, "mismatch Fa/FaWiersz/P_11 2")
	var invalid *ValidationError
	if errors.As(err, &invalid) {
		if e := invalid.Errors[0]; e.Given != "30.00" || e.Computed != "28.50" {
			t.Errorf("given %q, computed %q", e.Given, e.Computed)
		}
	}
}

func TestBuild_ExpectedTotals(t *testing.T) {
	invoice := func(totals Totals) error {
		_, err := testInvoice(item("100.00", "23"), item("10.00", "8"), item("5.00", "0 KR")).
			ExpectTotals(totals).Build()
		return err
	}
	wantErrors(t, invoice(Totals{Net: "115.00", VAT: "23.80", Gross: "138.80"}))
	wantErrors(t, invoice(Totals{Net: "115", VAT: "23.8"}))
	wantErrors(t, invoice(Totals{Net: "115,00"}), "invalid ExpectedTotals/Net")

	err := invoice(Totals{Net: "115.01", VAT: "23.79", Gross: "138.8"})
	wantErrors(t, err, "mismatch ExpectedTotals/Net", "mismatch ExpectedTotals/VAT")
	var invalid *ValidationError
	if errors.As(err, &invalid) {
		if e := invalid.Errors[1]; e.Given != "23.79" || e.Computed != "23.80" {
			t.Errorf("given %q, computed %q", e.Given, e.Computed)
		}
	}

	// Totals of a correction are differences.
	_, err = testInvoice().CorrectInvoice(testCorrection()).CorrectItem(item("100.00", "23"), item("90.00", "23")).
		ExpectTotals(Totals{Net: "-10.00", VAT: "-2.30", Gross: "-12.30"}).Build()
	wantErrors(t, err)

	// Totals of an invoice with a broken line are not known, so only their format is
	// checked.
	_, err = testInvoice(item("1,00", "23")).ExpectTotals(Totals{Net: "1.00", Gross: "1,23"}).Build()
	wantErrors(t, err, "invalid Fa/FaWiersz/P_11 1", "invalid ExpectedTotals/Gross")
}

func TestBuild_NIP(t *testing.T) {
	for _, nip := range []string{
		"9990000015", // wrong check digit
		"0987654321", "1002345678", "999000001", "99900000141",
		"999-000-00-14", "PL9990000014", "999000001A", " 9990000014",
	} {
		buyer := testBuyer()
		buyer.NIP = nip
		_, err := testInvoice(item("1.00", "23")).
			SetSeller("Sprzedawca", nip, testAddress()).SetBuyer(buyer).Build()
		t.Run(nip, func(t *testing.T) {
			wantErrors(t, err, "invalid Podmiot1/DaneIdentyfikacyjne/NIP", "invalid Podmiot2/DaneIdentyfikacyjne/NIP")
		})
	}
}

func TestBuild_Buyer(t *testing.T) {
	const id = "Podmiot2/DaneIdentyfikacyjne"
	tests := map[string]struct {
		buyer Buyer // without name and address
		want  string
	}{
		"no identifier":        {Buyer{}, "required " + id},
		"two identifiers":      {Buyer{NIP: testBuyerNIP, NoID: true}, "conflict " + id},
		"number without code":  {Buyer{EUVATNumber: "999999999"}, "required " + id + "/KodUE"},
		"code without number":  {Buyer{EUPrefix: "DE"}, "required " + id + "/NrVatUE"},
		"code outside the EU":  {Buyer{EUPrefix: "US", EUVATNumber: "1"}, "invalid " + id + "/KodUE"},
		"Polish number as EU":  {Buyer{EUPrefix: "PL", EUVATNumber: testBuyerNIP}, "invalid " + id + "/KodUE"},
		"number with prefix":   {Buyer{EUPrefix: "DE", EUVATNumber: "DE999999999"}, "invalid " + id + "/NrVatUE"},
		"number too long":      {Buyer{EUPrefix: "DE", EUVATNumber: "9999999999999"}, "invalid " + id + "/NrVatUE"},
		"number in lower case": {Buyer{EUPrefix: "AT", EUVATNumber: "u99999999"}, "invalid " + id + "/NrVatUE"},
		"French FR number":     {Buyer{EUPrefix: "FR", EUVATNumber: "FR999999999"}, ""},
		"other id, no country": {Buyer{ID: "X-1"}, ""},
		"country without id":   {Buyer{IDCountry: "US"}, "required " + id + "/NrID"},
		"unknown country":      {Buyer{IDCountry: "ZZ", ID: "1"}, "invalid " + id + "/KodKraju"},
		"id too long":          {Buyer{ID: strings.Repeat("1", 51)}, "invalid " + id + "/NrID"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			tc.buyer.Name, tc.buyer.Address = "Nabywca", testAddress()
			doc, err := testInvoice(item("1.00", "23")).SetBuyer(tc.buyer).BuildXML()
			if tc.want != "" {
				wantErrors(t, err, tc.want)
				return
			}
			wantErrors(t, err)
			checkSchema(t, doc)
		})
	}

	_, err := testInvoice(item("1.00", "23")).SetBuyer(Buyer{NIP: testBuyerNIP, Name: " "}).Build()
	wantErrors(t, err, "required "+id+"/Nazwa", "required Podmiot2/Adres/KodKraju", "required Podmiot2/Adres/AdresL1")
}

func TestBuild_Rates(t *testing.T) {
	for _, rate := range []string{"19", "ZW", "OO", "NP", "NN", "0", "np", "23%", "23.0", " 23"} {
		t.Run(rate, func(t *testing.T) {
			_, err := testInvoice(item("1.00", rate)).Build()
			wantErrors(t, err, "invalid Fa/FaWiersz/P_12 1")
		})
	}
	for _, rate := range []string{Stawka4, Stawka3} {
		_, err := testInvoice(item("1.00", rate)).Build()
		wantErrors(t, err, "unsupported Fa/FaWiersz/P_12 1")
	}
	_, err := testInvoice(item("1.00", "")).Build()
	wantErrors(t, err, "required Fa/FaWiersz/P_12 1")
}

func TestBuild_OutOfScope(t *testing.T) {
	for _, kind := range []string{RodzajZAL, RodzajROZ, RodzajUPR, RodzajKORZAL, RodzajKORROZ} {
		_, err := testInvoice(item("1.00", "23")).SetInvoiceType(kind).Build()
		wantErrors(t, err, "unsupported Fa/RodzajFaktury")
	}
	_, err := testInvoice(item("1.00", "23")).SetInvoiceType("FV").Build()
	wantErrors(t, err, "invalid Fa/RodzajFaktury")

	_, err = testInvoice(
		LineItem{Description: "x", UnitGrossPrice: "1.23", VATRate: "23"},
		LineItem{Description: "x", GrossValue: "1.23", VATRate: "23"},
	).Build()
	wantErrors(t, err, "unsupported Fa/FaWiersz/P_9B 1", "unsupported Fa/FaWiersz/P_11A 2")
}

func TestBuild_Exemption(t *testing.T) {
	const field = "Fa/Adnotacje/Zwolnienie"
	build := func(rate string, e Exemption) error {
		_, err := testInvoice(item("1.00", rate)).SetExemption(e).Build()
		return err
	}
	wantErrors(t, build("zw", Exemption{}), "required "+field)
	wantErrors(t, build("zw", Exemption{Act: " "}), "required "+field)
	wantErrors(t, build("zw", Exemption{Act: "a", Other: "b"}), "conflict "+field)
	wantErrors(t, build("zw", Exemption{Other: strings.Repeat("a", 257)}), "invalid "+field+"/P_19C")
	wantErrors(t, build("23", Exemption{Act: "a"}), "conflict "+field)
	wantErrors(t, build("ZW", Exemption{Act: "a"}), "invalid Fa/FaWiersz/P_12 1") // and nothing about the exemption
}

func TestBuild_ReverseCharge(t *testing.T) {
	const field = "Fa/Adnotacje/P_18"
	_, err := testInvoice(item("1.00", "np I")).Build()
	wantErrors(t, err, "required "+field)
	for _, rate := range []string{"oo", "np II"} {
		_, err = testInvoice(item("1.00", rate)).SetReverseCharge(false).Build()
		wantErrors(t, err, "conflict "+field)
	}
	_, err = testInvoice(item("1.00", "23")).SetReverseCharge(true).Build()
	wantErrors(t, err, "conflict "+field)

	doc := mustBuildXML(t, testInvoice(item("1.00", "np I"), item("1.00", "np II")))
	wantElement(t, doc, "P_18", "1")
}

func TestBuild_SplitPayment(t *testing.T) {
	const missing = "required Fa/Adnotacje/P_18A"
	atLimit, aboveLimit := item("12195.12", "23"), item("12195.13", "23") // 15000.00 and 15000.01 with VAT
	tests := map[string]struct {
		invoice *InvoiceBuilder
		want    []string
	}{
		"15000.00":              {testInvoice(annex15(atLimit)), nil},
		"15000.01":              {testInvoice(annex15(aboveLimit)), []string{missing}},
		"15000.01, no annex 15": {testInvoice(aboveLimit), nil},
		"split payment":         {testInvoice(annex15(aboveLimit)).SetSplitPayment(true), nil},
		"refused explicitly":    {testInvoice(annex15(aboveLimit)).SetSplitPayment(false), []string{missing}},
		// The total of the invoice counts, not that of the marked lines.
		"small line of annex 15": {
			testInvoice(item("15000.00", "0 KR"), annex15(item("0.01", "0 KR"))), []string{missing},
		},
		"foreign currency": {
			testInvoice(annex15(aboveLimit)).SetCurrency("EUR").SetExchangeRate("4.25"), nil,
		},
		"correction": {
			testInvoice().CorrectInvoice(testCorrection()).
				CorrectItem(annex15(item("0.00", "23")), annex15(aboveLimit)), nil,
		},
		"total not known": {
			testInvoice(annex15(aboveLimit), item("1,00", "23")), []string{"invalid Fa/FaWiersz/P_11 2"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := tc.invoice.Build()
			wantErrors(t, err, tc.want...)
		})
	}
}

func TestBuild_Currency(t *testing.T) {
	const field = "Fa/FaWiersz/KursWaluty"
	build := func(currency, exchangeRate, vatRate string) error {
		_, err := testInvoice(item("1.00", vatRate)).SetCurrency(currency).SetExchangeRate(exchangeRate).Build()
		return err
	}
	wantErrors(t, build("EUR", "", "23"), "required "+field)
	wantErrors(t, build("EUR", "", "0 KR"))
	wantErrors(t, build("PLN", "4.25", "23"), "conflict "+field)
	for _, rate := range []string{"4,25", "0", "0.000", "-4.25", "4.1234567"} {
		wantErrors(t, build("EUR", rate, "23"), "invalid "+field)
	}
	for _, currency := range []string{"", "eur", "EURO", "ZZZ", "EUR USD"} {
		wantErrors(t, build(currency, "", "0 KR"), "invalid Fa/KodWaluty")
	}

	// The lines before a correction have VAT, too.
	_, err := testInvoice().SetCurrency("EUR").CorrectInvoice(testCorrection()).
		CorrectItem(item("1.00", "23"), item("1.00", "0 KR")).Build()
	wantErrors(t, err, "required "+field)
}

func TestBuild_Correction(t *testing.T) {
	const original = "Fa/DaneFaKorygowanej"
	tests := map[string]struct {
		change func(c *CorrectedInvoice)
		want   string
	}{
		"no number":       {func(c *CorrectedInvoice) { c.Number = "" }, "required " + original + "/NrFaKorygowanej"},
		"in KSeF and not": {func(c *CorrectedInvoice) { c.OutsideKSeF = true }, "conflict " + original + "/NrKSeFN"},
		"unknown type":    {func(c *CorrectedInvoice) { c.Type = "4" }, "invalid Fa/TypKorekty"},
		"in KSeF or not": {
			func(c *CorrectedInvoice) { c.KSeFNumber = "" },
			"required " + original + "/NrKSeFFaKorygowanej",
		},
		"no date": {
			func(c *CorrectedInvoice) { c.IssueDate = time.Time{} },
			"required " + original + "/DataWystFaKorygowanej",
		},
		"malformed KSeF number": {
			func(c *CorrectedInvoice) { c.KSeFNumber = "9990000014-20260301" },
			"invalid " + original + "/NrKSeFFaKorygowanej",
		},
		"long reason": {
			func(c *CorrectedInvoice) { c.Reason = strings.Repeat("a", 257) },
			"invalid Fa/PrzyczynaKorekty",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			c := testCorrection()
			tc.change(&c)
			_, err := testInvoice().CorrectInvoice(c).CorrectItem(item("2", "23"), item("1", "23")).Build()
			wantErrors(t, err, tc.want)
		})
	}

	_, err := testInvoice(item("1.00", "23")).SetInvoiceType(RodzajKOR).Build()
	wantErrors(t, err, "required "+original)
	_, err = testInvoice(item("1.00", "23")).CorrectInvoice(testCorrection()).SetInvoiceType(RodzajVAT).Build()
	wantErrors(t, err, "conflict "+original)
	_, err = testInvoice().CorrectItem(item("2", "23"), item("1", "23")).Build()
	wantErrors(t, err, "conflict Fa/FaWiersz/StanPrzed 1")
	_, err = testInvoice().CorrectInvoice(testCorrection()).Build()
	wantErrors(t, err, "required Fa/FaWiersz")
}

func TestBuild_Dates(t *testing.T) {
	day := func(year int) time.Time { return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC) }
	for _, year := range []int{1, 2005, 2051, 20260} {
		_, err := testInvoice(item("1.00", "23")).SetDates(day(year), day(year+1)).
			SetPayment("", day(year), "").Build()
		if year == 2005 {
			wantErrors(t, err, "invalid Fa/P_1", "invalid Fa/Platnosc/TerminPlatnosci/Termin")
			continue
		}
		if year == 1 { // the zero time
			wantErrors(t, err, "required Fa/P_1", "invalid Fa/P_6")
			continue
		}
		wantErrors(t, err, "invalid Fa/P_1", "invalid Fa/P_6", "invalid Fa/Platnosc/TerminPlatnosci/Termin")
	}
}

func TestBuild_Payment(t *testing.T) {
	_, err := testInvoice(item("1.00", "23")).SetPayment("8", time.Time{}, "123").Build()
	wantErrors(t, err, "invalid Fa/Platnosc/FormaPlatnosci", "invalid Fa/Platnosc/RachunekBankowy/NrRB")

	doc := mustBuildXML(t, testInvoice(item("1.00", "23")))
	wantElement(t, doc, "Platnosc", "")
}

func TestBuild_Texts(t *testing.T) {
	name := func(s string) error {
		doc, err := testInvoice(LineItem{Description: s, NetValue: "1.00", VATRate: "23"}).BuildXML()
		if err == nil {
			checkSchema(t, doc)
		}
		return err
	}
	const field = "Fa/FaWiersz/P_7 1"
	wantErrors(t, name(strings.Repeat("ż", 512)))
	wantErrors(t, name(strings.Repeat("ż", 513)), "invalid "+field)
	wantErrors(t, name(" \n\t"), "required "+field)
	wantErrors(t, name("a\x00b"), "invalid "+field) // encoding/xml would replace it
	wantErrors(t, name("a\xffb"), "invalid "+field)
	wantErrors(t, name("a\uffffb"), "invalid "+field)

	doc := mustBuildXML(t, testInvoice(LineItem{Description: " <a> &\n\t \"b\" ", NetValue: "1.00", VATRate: "23"}))
	wantElement(t, doc, "P_7", `<a> & "b"`)

	// Optional texts that are blank are left out.
	address := testAddress()
	address.AdresL2, address.GLN = ptr(""), ptr(" ")
	i := item("1.00", "23")
	i.Unit = " "
	doc = mustBuildXML(t, testInvoice(i).SetSeller("Sprzedawca", testSellerNIP, address))
	wantElement(t, doc, "GLN", "")
	wantElement(t, doc, "P_8A", "")
	checkSchema(t, doc)
}

func TestBuild_LineCount(t *testing.T) {
	_, err := testInvoice().Build()
	wantErrors(t, err, "required Fa/FaWiersz")

	b := testInvoice()
	for range 10_000 {
		b.AddItem(item("1.00", "23"))
	}
	doc := mustBuildXML(t, b)
	wantElement(t, doc, "P_15", "12300.00")
	checkSchema(t, doc)

	_, err = b.AddItem(item("1.00", "23")).Build()
	wantErrors(t, err, "invalid Fa/FaWiersz")
}

func TestValidationError_Message(t *testing.T) {
	_, err := testInvoice(LineItem{Description: "tajne", NetValue: "1,00", VATRate: "23"}).SetInvoiceNumber("").Build()
	want := "fa3: invalid invoice: Fa/P_2: is required; " +
		"Fa/FaWiersz/P_11 (line 1): must be a decimal number like 1234.50"
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error = %v, want %s...", err, want)
	}
}

// enumeration returns the values that a simple type of a schema allows.
func enumeration(t *testing.T, file, name string) []string {
	t.Helper()
	nodes := enumerationNodes(t, file, name)
	values := make([]string, len(nodes))
	for i, node := range nodes {
		values[i] = node.Value
	}
	return values
}

func enumerationNodes(t *testing.T, file, name string) []xsdNode {
	t.Helper()
	schema := readSchema(t, file)
	for i := range schema.Children {
		c := &schema.Children[i]
		if c.XMLName.Local == "simpleType" && c.Name == name {
			return c.child("restriction").Children
		}
	}
	t.Fatalf("%s: no type %s", file, name)
	return nil
}

func TestCodes_MatchSchema(t *testing.T) {
	tests := map[string]struct {
		got  string
		want []string
	}{
		"currencies":   {currencyCodes, enumeration(t, schemaFile, "TKodWaluty")},
		"EU countries": {euCountryCodes, enumeration(t, schemaFile, "TKodyKrajowUE")},
		"countries":    {countryCodes, enumeration(t, importedDir+"/KodyKrajow_v10-0E.xsd", "TKodKraju")},
	}
	for name, tc := range tests {
		if want := strings.Join(tc.want, " "); tc.got != want {
			t.Errorf("%s:\n  got  %s\n  want %s", name, tc.got, want)
		}
	}
}

// The numbers mean nothing by themselves, so compare them with the descriptions.
func TestConstants_MeanWhatTheSchemaSays(t *testing.T) {
	tests := map[string]map[string]string{
		"TFormaPlatnosci": {
			PlatnoscGotowka: "Gotówka",
			PlatnoscKarta:   "Karta",
			PlatnoscBon:     "Bon",
			PlatnoscCzek:    "Czek",
			PlatnoscKredyt:  "Kredyt",
			PlatnoscPrzelew: "Przelew",
			PlatnoscMobilna: "Mobilna",
		},
		"TTypKorekty": {
			KorektaDataPierwotna: "Korekta skutkująca w dacie ujęcia faktury pierwotnej",
			KorektaDataKorekty:   "Korekta skutkująca w dacie wystawienia faktury korygującej",
			KorektaDataInna:      "Korekta skutkująca w dacie innej",
		},
	}
	for name, want := range tests {
		nodes := enumerationNodes(t, schemaFile, name)
		if len(nodes) != len(want) {
			t.Errorf("%s has %d values, want %d", name, len(nodes), len(want))
		}
		for _, node := range nodes {
			if want[node.Value] == "" || !strings.HasPrefix(node.Doc, want[node.Value]) {
				t.Errorf("%s %s means %q, not %q", name, node.Value, node.Doc, want[node.Value])
			}
		}
	}
}

func TestRates_CoverSchema(t *testing.T) {
	supported := strings.Split(testRates, ",")
	for _, rate := range enumeration(t, schemaFile, "TStawkaPodatku") {
		_, ok := lookupRate(rate)
		if want := rate != Stawka4 && rate != Stawka3; ok != want || slices.Contains(supported, rate) != want {
			t.Errorf("rate %q: supported = %v, want %v", rate, ok, want)
		}
	}
}

func TestBuild_NetValueIsRequired(t *testing.T) {
	// It is not computed from quantity and price.
	_, err := testInvoice(
		item("1.00", "23"),
		LineItem{Description: "x", Quantity: "2", UnitNetPrice: "3.00", VATRate: "23"},
	).Build()
	wantErrors(t, err, "required Fa/FaWiersz/P_11 2")
}
