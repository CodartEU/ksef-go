package fa3

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestRound_HalfAwayFromZero(t *testing.T) {
	tests := map[string]string{
		"0": "0.00", "0.004": "0.00", "0.005": "0.01", "0.0149999": "0.01", "0.015": "0.02", "0.025": "0.03",
		"-0.004": "0.00", "-0.005": "-0.01", "-0.0149999": "-0.01", "-0.015": "-0.02", "-0.025": "-0.03",
		"1.005": "1.01", "99.995": "100.00", "9999999999999999.99": "9999999999999999.99",
	}
	for in, want := range tests {
		x, _ := new(big.Rat).SetString(in)
		if got := formatAmount(round(x)); got != want {
			t.Errorf("round(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestBuildXML_LineVATIsPrintedOnlyIfComputedPerLine(t *testing.T) {
	items := []LineItem{item("0.03", "23"), item("10.00", "8"), item("5.00", "0 KR")}

	doc := mustBuildXML(t, testInvoice(items...).SetVATPerLine(true))
	if got, want := elements(t, doc, "P_11Vat"), []string{"0.01", "0.80"}; !slices.Equal(got, want) {
		t.Errorf("P_11Vat = %q, want %q", got, want)
	}

	doc = mustBuildXML(t, testInvoice(items...))
	wantElement(t, doc, "P_11Vat", "")
}

func TestBuildXML_AmountsArePrintedAsGiven(t *testing.T) {
	doc := mustBuildXML(t, testInvoice(priced("2.0", "0.10000000", "0.2", "23"), item("7", "23")))
	for name, want := range map[string][]string{
		"P_8B": {"2.0"}, "P_9A": {"0.10000000"}, "P_11": {"0.2", "7"}, "P_13_1": {"7.20"},
	} {
		if got := elements(t, doc, name); !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestBuildXML_CorrectionShowsBothStates(t *testing.T) {
	doc := mustBuildXML(t, testInvoice().
		CorrectInvoice(testCorrection()).
		CorrectItem(item("100.00", "8"), item("90.00", "23")).
		AddItem(item("1.00", "5")).
		CorrectItem(item("3.00", "23"), item("2.00", "23")))

	f := parseInvoice(t, doc)
	got := make([]string, 0, len(f.Fa.FaWiersz))
	for _, w := range f.Fa.FaWiersz {
		state := "after"
		if w.StanPrzed != nil {
			state = "before"
		}
		got = append(got, fmt.Sprintf("%d %s %s %s", w.NrWierszaFa, state, *w.P_11, *w.P_12))
	}
	want := []string{"1 before 100.00 8", "2 after 90.00 23", "3 after 1.00 5", "4 before 3.00 23", "5 after 2.00 23"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

func TestBuildXML_CorrectionIdentifiesTheOriginal(t *testing.T) {
	correct := func(c CorrectedInvoice) []byte {
		return mustBuildXML(t, testInvoice().CorrectInvoice(c).CorrectItem(item("2", "23"), item("1", "23")))
	}

	c := testCorrection()
	c.Reason, c.Type = "Błędna cena", KorektaDataKorekty
	inKSeF := correct(c)
	c.KSeFNumber, c.OutsideKSeF = "", true
	outside := correct(c)

	for name, want := range map[string]string{
		"PrzyczynaKorekty": "Błędna cena", "TypKorekty": "2",
		"DataWystFaKorygowanej": "2026-03-01", "NrFaKorygowanej": "FV/0",
		"NrKSeF": "1", "NrKSeFFaKorygowanej": "9990000014-20260301-0123456789AB-CD", "NrKSeFN": "",
	} {
		wantElement(t, inKSeF, name, want)
	}
	for name, want := range map[string]string{"NrKSeF": "", "NrKSeFFaKorygowanej": "", "NrKSeFN": "1"} {
		wantElement(t, outside, name, want)
	}
	checkSchema(t, inKSeF, outside)
}

// All fields but the amounts describe the state after the correction, so a line
// that was exempt or under the reverse charge only before does not count.
func TestBuildXML_CorrectionHasAnnotationsOfTheStateAfter(t *testing.T) {
	doc := mustBuildXML(t, testInvoice().
		CorrectInvoice(testCorrection()).
		CorrectItem(item("100.00", "zw"), item("100.00", "23")).
		CorrectItem(item("50.00", "oo"), item("50.00", "23")))

	for name, want := range map[string]string{
		"P_19": "", "P_19N": "1", "P_18": "2",
		"P_13_7": "-100.00", "P_13_10": "-50.00", "P_13_1": "150.00", "P_14_1": "34.50", "P_15": "34.50",
	} {
		wantElement(t, doc, name, want)
	}
	checkSchema(t, doc)
}

// The original may have been wrong in itself, and the lines before the
// correction have to repeat it.
func TestBuildXML_LineBeforeCorrectionMayBeInconsistent(t *testing.T) {
	wrong, right := priced("10", "100.00", "100.00", "23"), priced("10", "100.00", "1000.00", "23")

	doc := mustBuildXML(t, testInvoice().CorrectInvoice(testCorrection()).CorrectItem(wrong, right))
	wantElement(t, doc, "P_13_1", "900.00")

	_, err := testInvoice().CorrectInvoice(testCorrection()).CorrectItem(right, wrong).BuildXML()
	wantErrors(t, err, "mismatch Fa/FaWiersz/P_11 2")
}

// -------------------------------------------------------------------------
// Random invoices
// -------------------------------------------------------------------------

const testRates = "23,22,8,7,5,0 KR,0 WDT,0 EX,zw,oo,np I,np II"

// cents is an exact amount, computed without the code under test.
type cents int64

func (c cents) String() string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// vat rounds half away from zero.
func (c cents) vat(percent int64) cents {
	if c < 0 {
		return -(-c).vat(percent)
	}
	return cents((int64(c)*percent + 50) / 100)
}

func parseCents(t *testing.T, s string) cents {
	t.Helper()
	whole, fraction, ok := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	if !ok || len(fraction) != 2 {
		t.Fatalf("total %q does not have two decimal places", s)
	}
	var c cents
	if _, err := fmt.Sscanf(whole+fraction, "%d", &c); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(s, "-") {
		return -c
	}
	return c
}

// summary is the summary of an invoice, by element name.
type summary map[string]cents

func readSummary(t *testing.T, doc []byte) summary {
	t.Helper()
	s := summary{}
	for name, values := range allElements(t, doc) {
		if strings.HasPrefix(name, "P_13_") || strings.HasPrefix(name, "P_14_") || name == "P_15" {
			s[name] = parseCents(t, values[0])
		}
	}
	return s
}

// checkGross checks that P_15 is the sum of the printed parts.
func (s summary) checkGross(t *testing.T) {
	t.Helper()
	var sum cents
	for name, value := range s {
		if name != "P_15" && !strings.HasSuffix(name, "W") {
			sum += value
		}
	}
	if s["P_15"] != sum {
		t.Errorf("P_15 = %s, but the parts add up to %s: %v", s["P_15"], sum, s)
	}
}

type randomLine struct {
	net  cents
	rate string
}

func (l randomLine) item() LineItem { return item(l.net.String(), l.rate) }

func randomLineOf(rng *rand.Rand, rates []string) randomLine {
	limits := []int64{10, 1_000, 100_000, 1_000_000_000}
	net := rng.Int64N(limits[rng.IntN(len(limits))])
	if rng.IntN(10) == 0 {
		net = -net
	}
	return randomLine{cents(net), rates[rng.IntN(len(rates))]}
}

// expectedSummary computes the summary of lines with integers.
func expectedSummary(lines []randomLine, perLine bool) summary {
	fields := map[string]struct {
		field   string
		percent int64
	}{
		"23": {"1", 23}, "22": {"1", 22}, "8": {"2", 8}, "7": {"2", 7}, "5": {"3", 5},
		"0 KR": {"6_1", 0}, "0 WDT": {"6_2", 0}, "0 EX": {"6_3", 0},
		"zw": {"7", 0}, "np I": {"8", 0}, "np II": {"9", 0}, "oo": {"10", 0},
	}
	s, nets := summary{}, map[string]cents{}
	addVAT := func(rate string, net cents) {
		if f := fields[rate]; f.percent > 0 {
			s["P_14_"+f.field] += net.vat(f.percent)
			s["P_15"] += net.vat(f.percent)
		}
	}
	for _, l := range lines {
		s["P_13_"+fields[l.rate].field] += l.net
		s["P_15"] += l.net
		nets[l.rate] += l.net
		if perLine {
			addVAT(l.rate, l.net)
		}
	}
	if !perLine {
		for rate, net := range nets {
			addVAT(rate, net)
		}
	}
	return s
}

func wantSummary(t *testing.T, got, want summary) {
	t.Helper()
	for name := range want {
		if _, ok := got[name]; !ok {
			t.Errorf("%s is missing, want %s", name, want[name])
		}
	}
	for name, value := range got {
		if !strings.HasSuffix(name, "W") && value != want[name] {
			t.Errorf("%s = %s, want %s", name, value, want[name])
		}
	}
}

// completeRandom sets what the lines require.
func completeRandom(b *InvoiceBuilder, rates []string, perLine, foreign bool) *InvoiceBuilder {
	b.SetVATPerLine(perLine)
	if slices.Contains(rates, "zw") {
		b.SetExemption(Exemption{Act: "art. 43 ust. 1"})
	}
	if slices.Contains(rates, "np I") && !slices.Contains(rates, "oo") && !slices.Contains(rates, "np II") {
		b.SetReverseCharge(false)
	}
	if foreign {
		b.SetCurrency("EUR").SetExchangeRate("4.2567")
	}
	return b
}

// newRandom logs its seed, to repeat a failed test.
func newRandom(t *testing.T) *rand.Rand {
	t.Helper()
	seed := rand.Uint64() //nolint:gosec // not a secret
	t.Logf("seed %d", seed)
	return rand.New(rand.NewPCG(seed, 0)) //nolint:gosec // not a secret
}

func TestBuildXML_RandomInvoicesAddUp(t *testing.T) {
	t.Parallel()
	rng := newRandom(t)
	allRates := strings.Split(testRates, ",")

	docs := make([][]byte, 0, 200)
	for range cap(docs) {
		perLine, foreign := rng.IntN(2) == 0, rng.IntN(3) == 0
		b := testInvoice()
		count := 1 + rng.IntN(300)
		lines, used := make([]randomLine, 0, count), make([]string, 0, count)
		for range count {
			l := randomLineOf(rng, allRates)
			lines, used = append(lines, l), append(used, l.rate)
			b.AddItem(l.item())
		}

		doc := mustBuildXML(t, completeRandom(b, used, perLine, foreign))
		got := readSummary(t, doc)
		got.checkGross(t)
		wantSummary(t, got, expectedSummary(lines, perLine))
		docs = append(docs, doc)
	}
	checkSchema(t, docs...)
}

// A correction that lists all lines of the original must turn its totals into
// those of an invoice with the lines after the correction.
func TestBuildXML_RandomCorrectionsLeadToTheNewInvoice(t *testing.T) {
	t.Parallel()
	rng := newRandom(t)
	allRates := strings.Split(testRates, ",")

	docs := make([][]byte, 0, 200)
	for range cap(docs) {
		perLine, foreign := rng.IntN(2) == 0, rng.IntN(3) == 0
		original, correction, corrected := testInvoice(), testInvoice(), testInvoice()
		correction.CorrectInvoice(testCorrection())
		count := 1 + rng.IntN(30)
		ratesBefore, ratesAfter := make([]string, 0, count), make([]string, 0, count+1)
		for range count {
			before := randomLineOf(rng, allRates)
			after := randomLineOf(rng, allRates)
			switch rng.IntN(4) {
			case 0:
				after = before
			case 1:
				after.rate = before.rate
			}
			original.AddItem(before.item())
			corrected.AddItem(after.item())
			correction.CorrectItem(before.item(), after.item())
			ratesBefore, ratesAfter = append(ratesBefore, before.rate), append(ratesAfter, after.rate)
		}
		if rng.IntN(3) == 0 {
			added := randomLineOf(rng, allRates)
			correction.AddItem(added.item())
			corrected.AddItem(added.item())
			ratesAfter = append(ratesAfter, added.rate)
		}

		old := readSummary(t, mustBuildXML(t, completeRandom(original, ratesBefore, perLine, foreign)))
		doc := mustBuildXML(t, completeRandom(correction, ratesAfter, perLine, foreign))
		difference := readSummary(t, doc)
		difference.checkGross(t)
		for name, value := range difference {
			old[name] += value
		}
		final := readSummary(t, mustBuildXML(t, completeRandom(corrected, ratesAfter, perLine, foreign)))
		for name, value := range old {
			if value != final[name] { // a missing field is zero
				t.Errorf("%s: original and correction give %s, want %s", name, value, final[name])
			}
		}
		docs = append(docs, doc)
	}
	checkSchema(t, docs...)
}
