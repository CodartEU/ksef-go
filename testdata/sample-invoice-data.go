//go:build ignore

// sample-invoice-data.go prints a sample FA(3) invoice. It is not part of the
// module (see the build tag above). Run it directly:
//
//	KSEF_TEST_NIP=9990000014 go run testdata/sample-invoice-data.go
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/CodartEU/ksef-go/pkg/ksef/fa3"
)

// sampleInvoice returns a minimal invoice of the given seller. The buyer is made
// up.
func sampleInvoice(sellerNIP string) ([]byte, error) {
	now := time.Now()
	return fa3.NewInvoiceBuilder().
		SetSeller("Firma Testowa Sp. z o.o.", sellerNIP, fa3.Adres{
			KodKraju: "PL",
			AdresL1:  "ul. Testowa 1, 00-001 Warszawa",
		}).
		SetBuyer(fa3.Buyer{
			Name:    "Kontrahent Testowy Sp. z o.o.",
			NIP:     "9999999999",
			Address: fa3.Adres{KodKraju: "PL", AdresL1: "ul. Przykładowa 10, 30-001 Kraków"},
		}).
		SetInvoiceNumber(now.Format("TEST/2006/01/02/150405")).
		SetDates(now, now).
		SetPayment(fa3.PlatnoscPrzelew, now.AddDate(0, 0, 14), "PL61109010140000071219812874").
		AddItem(fa3.LineItem{
			Description:  "Usługa doradcza",
			Unit:         "usł.",
			Quantity:     "1",
			UnitNetPrice: "1000.00",
			NetValue:     "1000.00",
			VATRate:      fa3.Stawka23,
		}).
		BuildXML()
}

func main() {
	xmlBytes, err := sampleInvoice(os.Getenv("KSEF_TEST_NIP"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "build invoice:", err)
		os.Exit(1)
	}
	os.Stdout.Write(xmlBytes)
}
