package fa3

import (
	"bytes"
	"reflect"
	"testing"
	"time"
)

func TestBuildXML_Header(t *testing.T) {
	before := time.Now().Truncate(time.Second)
	doc := mustBuildXML(t, testInvoice(item("1.00", "23")))

	if !bytes.HasPrefix(doc, []byte(xmlDeclaration)) {
		t.Errorf("no XML declaration: %.60s", doc)
	}
	f := parseInvoice(t, doc)
	want := KodFormularza{Value: "FA", KodSystemowy: "FA (3)", WersjaSchemy: "1-0E"}
	if f.Naglowek.KodFormularza != want || f.Naglowek.WariantFormularza != 3 {
		t.Errorf("header = %+v", f.Naglowek)
	}
	created, err := time.Parse(time.RFC3339, f.Naglowek.DataWytworzeniaFa)
	if err != nil || created.Before(before) || created.After(time.Now()) {
		t.Errorf("DataWytworzeniaFa = %s (%v)", f.Naglowek.DataWytworzeniaFa, err)
	}
}

func TestBuildXML_AnnotationsThatDoNotApply(t *testing.T) {
	doc := mustBuildXML(t, testInvoice(item("1.00", "23")))
	for _, name := range []string{"P_16", "P_17", "P_18", "P_18A", "P_23"} {
		wantElement(t, doc, name, Nie)
	}
	for _, name := range []string{"P_19N", "P_22N", "P_PMarzyN"} {
		wantElement(t, doc, name, Tak)
	}
	wantElement(t, doc, "P_12_Zal_15", "")
}

func TestBuildXML_AnnotationsCanBeTakenBack(t *testing.T) {
	doc := mustBuildXML(t, testInvoice(item("1.00", "23")).
		SetSplitPayment(true).SetCashMethod(true).SetSelfBilling(true).
		SetSplitPayment(false).SetCashMethod(false).SetSelfBilling(false))
	for _, name := range []string{"P_16", "P_17", "P_18A"} {
		wantElement(t, doc, name, Nie)
	}
}

func TestBuildXML_SurvivesParsing(t *testing.T) {
	for _, tc := range supportedInvoices() {
		doc := mustBuildXML(t, tc.build(testInvoice(), testCorrection()))
		again, err := MarshalXML(parseInvoice(t, doc))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(doc, again) {
			t.Errorf("%s: changed by parsing and writing:\n%s\n%s", tc.name, doc, again)
		}
	}
}

func TestBuild_DateOfSupplyIsComparedByDay(t *testing.T) {
	issue := time.Date(2026, 3, 15, 8, 0, 0, 0, time.UTC)
	for _, sale := range []time.Time{issue, issue.Add(10 * time.Hour), {}} {
		doc := mustBuildXML(t, testInvoice(item("1.00", "23")).SetDates(issue, sale))
		wantElement(t, doc, "P_6", "")
	}
	doc := mustBuildXML(t, testInvoice(item("1.00", "23")).SetDates(issue, issue.Add(-9*time.Hour)))
	wantElement(t, doc, "P_6", "2026-03-14")
}

func TestBuild_ResultIsIndependentOfTheBuilder(t *testing.T) {
	b := testInvoice(item("1.00", "23")).SetCurrency("EUR").SetExchangeRate("4.25")
	first, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	line := &first.Fa.FaWiersz[0]
	*line.P_11, *line.P_12, *line.KursWaluty = "changed", "changed", "changed"

	second, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	third, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	second.Naglowek, third.Naglowek = Naglowek{}, Naglowek{}
	if !reflect.DeepEqual(second, third) || *second.Fa.FaWiersz[0].P_11 != "1.00" {
		t.Errorf("building twice differs:\n%+v\n%+v", second, third)
	}
}

func TestBuildXML_LocalGovernmentAndVATGroupAreSeparate(t *testing.T) {
	for _, tc := range []struct {
		jst, gv         bool
		wantJST, wantGV string
	}{
		{false, false, "2", "2"},
		{true, false, "1", "2"},
		{false, true, "2", "1"},
	} {
		buyer := testBuyer()
		buyer.JST, buyer.GV = tc.jst, tc.gv
		doc := mustBuildXML(t, testInvoice(item("1.00", "23")).SetBuyer(buyer))
		wantElement(t, doc, "JST", tc.wantJST)
		wantElement(t, doc, "GV", tc.wantGV)
	}
}
