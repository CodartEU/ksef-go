package fa3_test

import (
	"errors"
	"fmt"
	"time"

	"github.com/CodartEU/ksef-go/pkg/ksef/fa3"
)

// newInvoice returns an invoice that has everything but lines.
func newInvoice(number string) *fa3.InvoiceBuilder {
	issued := time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC)
	return fa3.NewInvoiceBuilder().
		SetSeller("Sprzedawca Sp. z o.o.", "9990000014", fa3.Adres{
			KodKraju: "PL", AdresL1: "ul. Przykładowa 1, 00-001 Warszawa",
		}).
		SetBuyer(fa3.Buyer{
			Name: "Nabywca S.A.", NIP: "9990000020",
			Address: fa3.Adres{KodKraju: "PL", AdresL1: "ul. Kupiecka 1, 30-001 Kraków"},
		}).
		SetInvoiceNumber(number).
		SetDates(issued, issued)
}

func ExampleInvoiceBuilder() {
	invoice, err := newInvoice("FV/2026/001").
		AddItem(fa3.LineItem{
			Description: "Towar A", Unit: "szt.",
			Quantity: "10", UnitNetPrice: "100.00", NetValue: "1000.00", VATRate: fa3.Stawka23,
		}).
		AddItem(fa3.LineItem{Description: "Towar B", NetValue: "250.00", VATRate: fa3.Stawka8}).
		Build()
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("VAT 23%:", *invoice.Fa.P_14_1)
	fmt.Println("VAT 8%:", *invoice.Fa.P_14_2)
	fmt.Println("Total:", invoice.Fa.P_15)
	// Output:
	// VAT 23%: 230.00
	// VAT 8%: 20.00
	// Total: 1500.00
}

func ExampleInvoiceBuilder_CorrectInvoice() {
	before := fa3.LineItem{
		Description: "Towar A", Unit: "szt.",
		Quantity: "10", UnitNetPrice: "100.00", NetValue: "1000.00", VATRate: fa3.Stawka23,
	}
	after := before
	after.Quantity, after.NetValue = "8", "800.00"

	invoice, err := newInvoice("KOR/2026/001").
		CorrectInvoice(fa3.CorrectedInvoice{
			Number:     "FV/2026/001",
			IssueDate:  time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC),
			KSeFNumber: "9990000014-20260302-0123456789AB-CD",
			Reason:     "Zwrot towaru",
			Type:       fa3.KorektaDataKorekty,
		}).
		CorrectItem(before, after).
		Build()
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("Net:", *invoice.Fa.P_13_1)
	fmt.Println("VAT:", *invoice.Fa.P_14_1)
	fmt.Println("Total:", invoice.Fa.P_15)
	// Output:
	// Net: -200.00
	// VAT: -46.00
	// Total: -246.00
}

func ExampleInvoiceBuilder_SetExchangeRate() {
	invoice, err := newInvoice("FV/2026/002").
		SetCurrency("EUR").
		SetExchangeRate("4.2512").
		AddItem(fa3.LineItem{Description: "Towar A", NetValue: "100.00", VATRate: fa3.Stawka23}).
		Build()
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("VAT in EUR:", *invoice.Fa.P_14_1)
	fmt.Println("VAT in PLN:", *invoice.Fa.P_14_1W)
	// Output:
	// VAT in EUR: 23.00
	// VAT in PLN: 97.78
}

func ExampleValidationError() {
	_, err := newInvoice("FV/2026/003").
		AddItem(fa3.LineItem{Description: "Towar A", NetValue: "1234,50", VATRate: fa3.Stawka23}).
		AddItem(fa3.LineItem{Description: "Szkolenie", NetValue: "100.00", VATRate: fa3.StawkaZW}).
		Build()

	var invalid *fa3.ValidationError
	if errors.As(err, &invalid) {
		for _, e := range invalid.Errors {
			fmt.Println(e.Code, e.Field, e.Line)
		}
	}
	// Output:
	// invalid Fa/FaWiersz/P_11 1
	// required Fa/Adnotacje/Zwolnienie 0
}
