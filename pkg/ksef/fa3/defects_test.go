package fa3

import (
	"testing"
	"time"
)

// defectInvoice is a valid invoice but for its lines.
func defectInvoice(items ...LineItem) *InvoiceBuilder {
	day := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	b := NewInvoiceBuilder().
		SetSeller("Sprzedawca", "9990000014", Adres{KodKraju: "PL", AdresL1: "ul. Testowa 1"}).
		SetBuyer("Nabywca", "9999999999", Adres{KodKraju: "PL", AdresL1: "ul. Testowa 2"}).
		SetInvoiceNumber("FV/1").
		SetDates(day, day)
	for _, item := range items {
		b.AddItem(item)
	}
	return b
}

func mustBuildXML(t *testing.T, b *InvoiceBuilder) []byte {
	t.Helper()
	doc, err := b.BuildXML()
	if err != nil {
		t.Fatalf("BuildXML: %v", err)
	}
	return doc
}

func TestDefect_AmountWithCommaIsRefused(t *testing.T) {
	doc, err := defectInvoice(LineItem{Description: "a", NetValue: "1234,50", VATRate: "23"}).BuildXML()
	if err == nil {
		t.Errorf("no error, P_15 = %q", elements(t, doc, "P_15"))
	}
}

func TestDefect_GrossTotalIsSumOfPrintedParts(t *testing.T) {
	doc := mustBuildXML(t, defectInvoice(
		LineItem{Description: "a", NetValue: "0.02", VATRate: "23"},
		LineItem{Description: "b", NetValue: "0.05", VATRate: "8"},
		LineItem{Description: "c", NetValue: "0.09", VATRate: "5"},
	))
	wantElement(t, doc, "P_15", "0.16")
	checkSchema(t, doc)
}

func TestDefect_RatesOfTheSchema(t *testing.T) {
	tests := map[string]struct{ net, vat, vatValue string }{
		"23":    {"P_13_1", "P_14_1", "23.00"},
		"22":    {"P_13_1", "P_14_1", "22.00"},
		"8":     {"P_13_2", "P_14_2", "8.00"},
		"7":     {"P_13_2", "P_14_2", "7.00"},
		"5":     {"P_13_3", "P_14_3", "5.00"},
		"0 KR":  {net: "P_13_6_1"},
		"0 WDT": {net: "P_13_6_2"},
		"0 EX":  {net: "P_13_6_3"},
		"np II": {net: "P_13_9"},
		"oo":    {net: "P_13_10"},
	}
	for rate, tc := range tests {
		t.Run(rate, func(t *testing.T) {
			doc := mustBuildXML(t, defectInvoice(LineItem{Description: "a", NetValue: "100.00", VATRate: rate}))
			wantElement(t, doc, tc.net, "100.00")
			if tc.vat != "" {
				wantElement(t, doc, tc.vat, tc.vatValue)
			}
			checkSchema(t, doc)
		})
	}
}

func TestDefect_RatesUnknownToTheSchemaAreRefused(t *testing.T) {
	for _, rate := range []string{"ZW", "OO", "NP", "NN", "0", "19"} {
		if _, err := defectInvoice(LineItem{Description: "a", NetValue: "1.00", VATRate: rate}).BuildXML(); err == nil {
			t.Errorf("rate %q: no error", rate)
		}
	}
}

func TestDefect_ReverseChargeIsKeptNextToServicesAbroad(t *testing.T) {
	doc := mustBuildXML(t, defectInvoice(
		LineItem{Description: "a", NetValue: "10.00", VATRate: "oo"},
		LineItem{Description: "b", NetValue: "20.00", VATRate: "np II"},
	))
	wantElement(t, doc, "P_13_10", "10.00")
	wantElement(t, doc, "P_13_9", "20.00")
	wantElement(t, doc, "P_18", "1")
}

func TestDefect_ExemptionNeedsLegalBasis(t *testing.T) {
	doc, err := defectInvoice(LineItem{Description: "a", NetValue: "1.00", VATRate: "zw"}).BuildXML()
	if err == nil {
		t.Errorf("no error, P_19N = %q", elements(t, doc, "P_19N"))
	}
}

func TestDefect_ForeignCurrencyWithVATNeedsExchangeRate(t *testing.T) {
	_, err := defectInvoice(LineItem{Description: "a", NetValue: "1.00", VATRate: "23"}).SetCurrency("EUR").BuildXML()
	if err == nil {
		t.Error("no error")
	}
}

func TestDefect_SaleDateEqualToIssueDateIsLeftOut(t *testing.T) {
	doc := mustBuildXML(t, defectInvoice(LineItem{Description: "a", NetValue: "1.00", VATRate: "23"}))
	wantElement(t, doc, "P_6", "")
}
