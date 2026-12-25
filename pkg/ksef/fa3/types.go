// Package fa3 builds FA(3) e-invoices, the XML format of the Polish National
// e-Invoicing System (KSeF). The Ministry of Finance publishes the schema at:
//
//	http://crd.gov.pl/wzor/2025/06/25/13775/
//
// Most callers only need [InvoiceBuilder]: it takes the data of an invoice,
// computes the totals, checks everything and returns XML that is valid against
// the schema. [Faktura] and the types below it mirror the complete schema, for
// what the builder does not cover and for reading invoices.
//
// Amounts, prices, quantities and exchange rates are decimal strings such as
// "1234.50". They are never converted to floating point.
package fa3

import "encoding/xml"

// Namespace is the XML namespace for the FA(3) invoice schema.
const Namespace = "http://crd.gov.pl/wzor/2025/06/25/13775/"

// Invoice types (RodzajFaktury).
const (
	// RodzajVAT is a standard VAT invoice.
	RodzajVAT = "VAT"
	// RodzajKOR is a corrective invoice.
	RodzajKOR = "KOR"
	// RodzajZAL is an advance payment invoice.
	RodzajZAL = "ZAL"
	// RodzajROZ is a settlement invoice for prior advances (art. 106f ust. 3).
	RodzajROZ = "ROZ"
	// RodzajUPR is a simplified invoice (art. 106e ust. 5 pkt 3).
	RodzajUPR = "UPR"
	// RodzajKORZAL corrects an advance payment invoice.
	RodzajKORZAL = "KOR_ZAL"
	// RodzajKORROZ corrects a settlement invoice.
	RodzajKORROZ = "KOR_ROZ"
)

// Payment methods (FormaPlatnosci).
const (
	// PlatnoscGotowka is cash.
	PlatnoscGotowka = "1"
	// PlatnoscKarta is a payment card.
	PlatnoscKarta = "2"
	// PlatnoscBon is a voucher.
	PlatnoscBon = "3"
	// PlatnoscCzek is a check.
	PlatnoscCzek = "4"
	// PlatnoscKredyt is a credit.
	PlatnoscKredyt = "5"
	// PlatnoscPrzelew is a bank transfer.
	PlatnoscPrzelew = "6"
	// PlatnoscMobilna is a mobile payment.
	PlatnoscMobilna = "7"
)

// Effects of a correction in the VAT records (TypKorekty).
const (
	// KorektaDataPierwotna takes effect on the date of the original invoice.
	KorektaDataPierwotna = "1"
	// KorektaDataKorekty takes effect on the date of the corrective invoice.
	KorektaDataKorekty = "2"
	// KorektaDataInna takes effect on another date, or on different dates for
	// different lines.
	KorektaDataInna = "3"
)

// Values of the fields that are either yes or no, such as P_16 to P_18A.
// Fields that are present or missing, such as P_19 and P_19N, take only Tak.
const (
	// Tak means yes.
	Tak = "1"
	// Nie means no.
	Nie = "2"
)

// Values of Podmiot2.JST.
const (
	JSTTak = 1 // The invoice concerns a subunit of a local government unit.
	JSTNie = 2 // It does not.
)

// Values of Podmiot2.GV.
const (
	GVTak = 1 // The invoice concerns a member of a VAT group.
	GVNie = 2 // It does not.
)

// The structs below follow the order of the schema, which is the order of the
// elements in the XML. Pointers and slices are elements that may be missing,
// also because the schema offers a choice. TestTypes_MatchSchema compares every
// field with the schema.

// Faktura is the root element of an FA(3) document.
type Faktura struct {
	XMLName xml.Name `xml:"http://crd.gov.pl/wzor/2025/06/25/13775/ Faktura"`

	// Naglowek has the form code and the time at which the document was created.
	Naglowek Naglowek `xml:"Naglowek"`
	// Podmiot1 is the seller.
	Podmiot1 Podmiot1 `xml:"Podmiot1"`
	// Podmiot2 is the buyer.
	Podmiot2 Podmiot2 `xml:"Podmiot2"`
	// Podmiot3 lists other parties, for example a factor or a recipient.
	Podmiot3 []Podmiot3 `xml:"Podmiot3,omitempty"`
	// PodmiotUpowazniony is a party authorized to issue the invoice, for example a
	// bailiff or a tax representative.
	PodmiotUpowazniony *PodmiotUpowazniony `xml:"PodmiotUpowazniony,omitempty"`
	// Fa is the invoice itself.
	Fa Fa `xml:"Fa"`
	// Stopka is the footer.
	Stopka *Stopka `xml:"Stopka,omitempty"`
	// Zalacznik is an attachment with additional data.
	Zalacznik *Zalacznik `xml:"Zalacznik,omitempty"`
}

// Naglowek is the document header.
type Naglowek struct {
	KodFormularza KodFormularza `xml:"KodFormularza"`
	// WariantFormularza is 3 for FA(3).
	WariantFormularza uint8 `xml:"WariantFormularza"`
	// DataWytworzeniaFa is when the document was created (xsd:dateTime).
	DataWytworzeniaFa string `xml:"DataWytworzeniaFa"`
	// SystemInfo names the software that created the document.
	SystemInfo *string `xml:"SystemInfo,omitempty"`
}

// KodFormularza is the form code with its fixed attributes.
type KodFormularza struct {
	// Value is "FA".
	Value string `xml:",chardata"`
	// KodSystemowy is "FA (3)".
	KodSystemowy string `xml:"kodSystemowy,attr"`
	// WersjaSchemy is "1-0E".
	WersjaSchemy string `xml:"wersjaSchemy,attr"`
}

// -------------------------------------------------------------------------
// Parties
// -------------------------------------------------------------------------

// Podmiot1 is the seller.
type Podmiot1 struct {
	// PrefiksPodatnika is the EU VAT prefix of the seller for the cases of art. 97
	// ust. 10 pkt 2 and 3 and art. 136 ust. 1 pkt 3.
	PrefiksPodatnika    *string             `xml:"PrefiksPodatnika,omitempty"`
	NrEORI              *string             `xml:"NrEORI,omitempty"`
	DaneIdentyfikacyjne DaneIdentyfikacyjne `xml:"DaneIdentyfikacyjne"`
	Adres               Adres               `xml:"Adres"`
	// AdresKoresp is the address for correspondence.
	AdresKoresp *Adres `xml:"AdresKoresp,omitempty"`
	// DaneKontaktowe has at most 3 entries.
	DaneKontaktowe []DaneKontaktowe `xml:"DaneKontaktowe,omitempty"`
	// StatusInfoPodatnika is only set for a seller in liquidation (1),
	// restructuring (2) or bankruptcy (3), or for an inherited enterprise (4).
	StatusInfoPodatnika *string `xml:"StatusInfoPodatnika,omitempty"`
}

// Podmiot2 is the buyer.
type Podmiot2 struct {
	NrEORI              *string                     `xml:"NrEORI,omitempty"`
	DaneIdentyfikacyjne DaneIdentyfikacyjnePodmiot2 `xml:"DaneIdentyfikacyjne"`
	// Adres may only be missing in the cases of art. 106e ust. 5 pkt 3.
	Adres       *Adres `xml:"Adres,omitempty"`
	AdresKoresp *Adres `xml:"AdresKoresp,omitempty"`
	// DaneKontaktowe has at most 3 entries.
	DaneKontaktowe []DaneKontaktowe `xml:"DaneKontaktowe,omitempty"`
	// NrKlienta is the customer number the buyer uses in contracts or orders.
	NrKlienta *string `xml:"NrKlienta,omitempty"`
	// IDNabywcy links the data of a buyer on a corrective invoice.
	IDNabywcy *string `xml:"IDNabywcy,omitempty"`
	// JST tells whether the invoice concerns a subunit of a local government unit.
	// With [JSTTak], a Podmiot3 with role 8 gives the subunit access to the invoice.
	JST int `xml:"JST"`
	// GV tells whether the invoice concerns a member of a VAT group. With [GVTak],
	// a Podmiot3 with role 10 gives the member access to the invoice.
	GV int `xml:"GV"`
}

// Podmiot3 is another party connected with the invoice.
type Podmiot3 struct {
	// IDNabywcy links the data of a buyer on a corrective invoice.
	IDNabywcy           *string                     `xml:"IDNabywcy,omitempty"`
	NrEORI              *string                     `xml:"NrEORI,omitempty"`
	DaneIdentyfikacyjne DaneIdentyfikacyjnePodmiot3 `xml:"DaneIdentyfikacyjne"`
	Adres               *Adres                      `xml:"Adres,omitempty"`
	AdresKoresp         *Adres                      `xml:"AdresKoresp,omitempty"`
	// DaneKontaktowe has at most 3 entries.
	DaneKontaktowe []DaneKontaktowe `xml:"DaneKontaktowe,omitempty"`
	// Rola is 1 factor, 2 recipient, 3 original entity, 4 additional buyer,
	// 5 issuer, 6 payer, 7 or 8 local government unit as issuer or recipient, 9 or
	// 10 VAT group member as issuer or recipient, 11 employee.
	Rola *string `xml:"Rola,omitempty"`
	// RolaInna is [Tak] for any other role, which OpisRoli describes.
	RolaInna *string `xml:"RolaInna,omitempty"`
	OpisRoli *string `xml:"OpisRoli,omitempty"`
	// Udzial is the share of an additional buyer in percent.
	Udzial    *string `xml:"Udzial,omitempty"`
	NrKlienta *string `xml:"NrKlienta,omitempty"`
}

// PodmiotUpowazniony is a party authorized to issue the invoice.
type PodmiotUpowazniony struct {
	NrEORI              *string             `xml:"NrEORI,omitempty"`
	DaneIdentyfikacyjne DaneIdentyfikacyjne `xml:"DaneIdentyfikacyjne"`
	Adres               Adres               `xml:"Adres"`
	AdresKoresp         *Adres              `xml:"AdresKoresp,omitempty"`
	// DaneKontaktowe has at most 3 entries.
	DaneKontaktowe []DaneKontaktowePU `xml:"DaneKontaktowe,omitempty"`
	// RolaPU is 1 enforcement authority, 2 bailiff, 3 tax representative.
	RolaPU string `xml:"RolaPU"`
}

// DaneIdentyfikacyjne identifies a party that has a Polish NIP.
type DaneIdentyfikacyjne struct {
	// NIP is the Polish tax number, 10 digits without separators.
	NIP   string `xml:"NIP"`
	Nazwa string `xml:"Nazwa"`
}

// DaneIdentyfikacyjnePodmiot2 identifies a buyer by exactly one of: NIP; KodUE
// and NrVatUE; NrID with an optional KodKraju; BrakID.
type DaneIdentyfikacyjnePodmiot2 struct {
	// NIP is the Polish tax number.
	NIP *string `xml:"NIP,omitempty"`
	// KodUE is the prefix of the EU VAT number, for example "DE".
	KodUE *string `xml:"KodUE,omitempty"`
	// NrVatUE is the EU VAT number without its prefix.
	NrVatUE *string `xml:"NrVatUE,omitempty"`
	// KodKraju is the country that issued NrID.
	KodKraju *string `xml:"KodKraju,omitempty"`
	// NrID is any other tax number.
	NrID *string `xml:"NrID,omitempty"`
	// BrakID is [Tak] if the buyer has no tax number or it is not on the invoice.
	BrakID *string `xml:"BrakID,omitempty"`
	// Nazwa may only be missing in the cases of art. 106e ust. 5 pkt 3.
	Nazwa *string `xml:"Nazwa,omitempty"`
}

// DaneIdentyfikacyjnePodmiot3 identifies another party by exactly one of: NIP;
// IDWew; KodUE and NrVatUE; NrID with an optional KodKraju; BrakID.
type DaneIdentyfikacyjnePodmiot3 struct {
	NIP *string `xml:"NIP,omitempty"`
	// IDWew is an internal identifier: a NIP, a hyphen and 5 digits.
	IDWew    *string `xml:"IDWew,omitempty"`
	KodUE    *string `xml:"KodUE,omitempty"`
	NrVatUE  *string `xml:"NrVatUE,omitempty"`
	KodKraju *string `xml:"KodKraju,omitempty"`
	NrID     *string `xml:"NrID,omitempty"`
	BrakID   *string `xml:"BrakID,omitempty"`
	Nazwa    *string `xml:"Nazwa,omitempty"`
}

// Adres is a postal address.
type Adres struct {
	// KodKraju is the ISO 3166-1 alpha-2 country code, for example "PL".
	KodKraju string `xml:"KodKraju"`
	// AdresL1 is the first address line.
	AdresL1 string `xml:"AdresL1"`
	// AdresL2 is the second address line.
	AdresL2 *string `xml:"AdresL2,omitempty"`
	// GLN is the GS1 Global Location Number.
	GLN *string `xml:"GLN,omitempty"`
}

// DaneKontaktowe has contact details.
type DaneKontaktowe struct {
	Email   *string `xml:"Email,omitempty"`
	Telefon *string `xml:"Telefon,omitempty"`
}

// DaneKontaktowePU has contact details of a PodmiotUpowazniony.
type DaneKontaktowePU struct {
	EmailPU   *string `xml:"EmailPU,omitempty"`
	TelefonPU *string `xml:"TelefonPU,omitempty"`
}

// -------------------------------------------------------------------------
// Invoice
// -------------------------------------------------------------------------

// Fa is the body of the invoice. Amounts are in the currency of the invoice,
// except P_14_xW. On a corrective invoice P_13_x, P_14_x and P_15 are the
// differences, all other fields describe the state after the correction.
type Fa struct {
	// KodWaluty is the ISO 4217 currency code.
	KodWaluty string `xml:"KodWaluty"`
	// P_1 is the issue date (YYYY-MM-DD).
	P_1 string `xml:"P_1"`
	// P_1M is the place of issue.
	P_1M *string `xml:"P_1M,omitempty"`
	// P_2 is the invoice number.
	P_2 string `xml:"P_2"`
	// WZ lists the numbers of warehouse documents.
	WZ []string `xml:"WZ,omitempty"`
	// P_6 is the date of supply, common to all lines, if it differs from P_1.
	P_6 *string `xml:"P_6,omitempty"`
	// OkresFa is the period of the invoice, instead of P_6.
	OkresFa *OkresFa `xml:"OkresFa,omitempty"`

	// P_13_1 is the net value at 23% or 22%, P_14_1 the VAT, P_14_1W the VAT in PLN
	// on an invoice in a foreign currency.
	P_13_1  *string `xml:"P_13_1,omitempty"`
	P_14_1  *string `xml:"P_14_1,omitempty"`
	P_14_1W *string `xml:"P_14_1W,omitempty"`
	// P_13_2 is the net value at 8% or 7%, P_14_2 the VAT, P_14_2W the VAT in PLN.
	P_13_2  *string `xml:"P_13_2,omitempty"`
	P_14_2  *string `xml:"P_14_2,omitempty"`
	P_14_2W *string `xml:"P_14_2W,omitempty"`
	// P_13_3 is the net value at 5%, P_14_3 the VAT, P_14_3W the VAT in PLN.
	P_13_3  *string `xml:"P_13_3,omitempty"`
	P_14_3  *string `xml:"P_14_3,omitempty"`
	P_14_3W *string `xml:"P_14_3W,omitempty"`
	// P_13_4 is the net value of taxi services at the flat rate, P_14_4 the VAT,
	// P_14_4W the VAT in PLN.
	P_13_4  *string `xml:"P_13_4,omitempty"`
	P_14_4  *string `xml:"P_14_4,omitempty"`
	P_14_4W *string `xml:"P_14_4W,omitempty"`
	// P_13_5 is the net value in the special procedure of chapter XII/6a (OSS),
	// P_14_5 the foreign VAT.
	P_13_5 *string `xml:"P_13_5,omitempty"`
	P_14_5 *string `xml:"P_14_5,omitempty"`
	// P_13_6_1 is the value at 0%, except P_13_6_2 and P_13_6_3.
	P_13_6_1 *string `xml:"P_13_6_1,omitempty"`
	// P_13_6_2 is the value of intra-Community supplies of goods (WDT) at 0%.
	P_13_6_2 *string `xml:"P_13_6_2,omitempty"`
	// P_13_6_3 is the value of exports at 0%.
	P_13_6_3 *string `xml:"P_13_6_3,omitempty"`
	// P_13_7 is the value of exempt supplies.
	P_13_7 *string `xml:"P_13_7,omitempty"`
	// P_13_8 is the value of supplies outside Poland, except P_13_5 and P_13_9.
	P_13_8 *string `xml:"P_13_8,omitempty"`
	// P_13_9 is the value of services under art. 100 ust. 1 pkt 4.
	P_13_9 *string `xml:"P_13_9,omitempty"`
	// P_13_10 is the value of supplies under the domestic reverse charge.
	P_13_10 *string `xml:"P_13_10,omitempty"`
	// P_13_11 is the value of supplies in the margin scheme.
	P_13_11 *string `xml:"P_13_11,omitempty"`

	// P_15 is the total amount due.
	P_15 string `xml:"P_15"`
	// KursWalutyZ is the exchange rate of an advance payment invoice.
	KursWalutyZ *string `xml:"KursWalutyZ,omitempty"`

	Adnotacje Adnotacje `xml:"Adnotacje"`
	// RodzajFaktury is the invoice type, one of the Rodzaj constants.
	RodzajFaktury string `xml:"RodzajFaktury"`

	// PrzyczynaKorekty is the reason for the correction.
	PrzyczynaKorekty *string `xml:"PrzyczynaKorekty,omitempty"`
	// TypKorekty is one of the Korekta constants.
	TypKorekty *string `xml:"TypKorekty,omitempty"`
	// DaneFaKorygowanej identifies the corrected invoices.
	DaneFaKorygowanej []DaneFaKorygowanej `xml:"DaneFaKorygowanej,omitempty"`
	// OkresFaKorygowanej is the period of a rebate under art. 106j ust. 3.
	OkresFaKorygowanej *string `xml:"OkresFaKorygowanej,omitempty"`
	// NrFaKorygowany is the right number of the corrected invoice if the correction
	// is about that number.
	NrFaKorygowany *string `xml:"NrFaKorygowany,omitempty"`
	// Podmiot1K has the seller as on the corrected invoice if the correction is
	// about the seller.
	Podmiot1K *Podmiot1K `xml:"Podmiot1K,omitempty"`
	// Podmiot2K has the buyers as on the corrected invoice if the correction is
	// about them.
	Podmiot2K []Podmiot2K `xml:"Podmiot2K,omitempty"`
	// P_15ZK is the amount before the correction of an advance payment or
	// settlement invoice, KursWalutyZK the exchange rate before it.
	P_15ZK       *string `xml:"P_15ZK,omitempty"`
	KursWalutyZK *string `xml:"KursWalutyZK,omitempty"`

	// ZaliczkaCzesciowa lists the payments of an invoice for several advances.
	ZaliczkaCzesciowa []ZaliczkaCzesciowa `xml:"ZaliczkaCzesciowa,omitempty"`
	// FP is [Tak] for an invoice under art. 109 ust. 3d.
	FP *string `xml:"FP,omitempty"`
	// TP is [Tak] if seller and buyer are related.
	TP *string `xml:"TP,omitempty"`
	// DodatkowyOpis has data for which there is no other field.
	DodatkowyOpis []KluczWartosc `xml:"DodatkowyOpis,omitempty"`
	// FakturaZaliczkowa lists earlier advance payment invoices.
	FakturaZaliczkowa []FakturaZaliczkowa `xml:"FakturaZaliczkowa,omitempty"`
	// ZwrotAkcyzy is [Tak] if a farmer needs the invoice for an excise refund.
	ZwrotAkcyzy *string `xml:"ZwrotAkcyzy,omitempty"`
	// FaWiersz lists the invoice lines, at most 10000.
	FaWiersz []FaWiersz `xml:"FaWiersz,omitempty"`
	// Rozliczenie has additional charges and deductions.
	Rozliczenie *Rozliczenie `xml:"Rozliczenie,omitempty"`
	// Platnosc has the terms of payment.
	Platnosc *Platnosc `xml:"Platnosc,omitempty"`
	// WarunkiTransakcji has the terms of the transaction.
	WarunkiTransakcji *WarunkiTransakcji `xml:"WarunkiTransakcji,omitempty"`
	// Zamowienie is the order of an advance payment invoice.
	Zamowienie *Zamowienie `xml:"Zamowienie,omitempty"`
}

// OkresFa is the period an invoice covers.
type OkresFa struct {
	P_6_Od string `xml:"P_6_Od"`
	P_6_Do string `xml:"P_6_Do"`
}

// KluczWartosc is a key with a value, optionally about a single line.
type KluczWartosc struct {
	NrWiersza *uint32 `xml:"NrWiersza,omitempty"`
	Klucz     string  `xml:"Klucz"`
	Wartosc   string  `xml:"Wartosc"`
}

// ZaliczkaCzesciowa is one payment of an invoice for several advances.
type ZaliczkaCzesciowa struct {
	// P_6Z is the date of the payment.
	P_6Z string `xml:"P_6Z"`
	// P_15Z is its amount.
	P_15Z string `xml:"P_15Z"`
	// KursWalutyZW is the exchange rate.
	KursWalutyZW *string `xml:"KursWalutyZW,omitempty"`
}

// FakturaZaliczkowa identifies an advance payment invoice, either by its KSeF
// number or, if it was issued outside KSeF, by NrKSeFZN and NrFaZaliczkowej.
type FakturaZaliczkowa struct {
	NrKSeFZN            *string `xml:"NrKSeFZN,omitempty"`
	NrFaZaliczkowej     *string `xml:"NrFaZaliczkowej,omitempty"`
	NrKSeFFaZaliczkowej *string `xml:"NrKSeFFaZaliczkowej,omitempty"`
}

// FaWiersz is an invoice line.
type FaWiersz struct {
	// NrWierszaFa is the line number, starting with 1.
	NrWierszaFa uint32 `xml:"NrWierszaFa"`
	// UU_ID is a unique identifier of the line.
	UU_ID *string `xml:"UU_ID,omitempty"`
	// P_6A is the date of supply if it differs between the lines.
	P_6A *string `xml:"P_6A,omitempty"`
	// P_7 is the name of the goods or services.
	P_7 *string `xml:"P_7,omitempty"`
	// Indeks is the seller's own code of the goods or services.
	Indeks *string `xml:"Indeks,omitempty"`
	// GTIN is the Global Trade Item Number.
	GTIN *string `xml:"GTIN,omitempty"`
	// PKWiU, CN and PKOB are symbols of Polish and EU classifications.
	PKWiU *string `xml:"PKWiU,omitempty"`
	CN    *string `xml:"CN,omitempty"`
	PKOB  *string `xml:"PKOB,omitempty"`
	// P_8A is the unit of measurement.
	P_8A *string `xml:"P_8A,omitempty"`
	// P_8B is the quantity.
	P_8B *string `xml:"P_8B,omitempty"`
	// P_9A is the net unit price.
	P_9A *string `xml:"P_9A,omitempty"`
	// P_9B is the gross unit price (art. 106e ust. 7 and 8).
	P_9B *string `xml:"P_9B,omitempty"`
	// P_10 is the amount of discounts that the unit price does not include.
	P_10 *string `xml:"P_10,omitempty"`
	// P_11 is the net value of the line.
	P_11 *string `xml:"P_11,omitempty"`
	// P_11A is the gross value of the line (art. 106e ust. 7 and 8).
	P_11A *string `xml:"P_11A,omitempty"`
	// P_11Vat is the VAT on the line (art. 106e ust. 10).
	P_11Vat *string `xml:"P_11Vat,omitempty"`
	// P_12 is the VAT rate, one of the Stawka constants.
	P_12 *string `xml:"P_12,omitempty"`
	// P_12_XII is the foreign VAT rate in the special procedure of chapter XII/6a.
	P_12_XII *string `xml:"P_12_XII,omitempty"`
	// P_12_Zal_15 is [Tak] for goods and services listed in annex 15 of the VAT Act.
	P_12_Zal_15 *string `xml:"P_12_Zal_15,omitempty"`
	// KwotaAkcyzy is the excise duty in the price.
	KwotaAkcyzy *string `xml:"KwotaAkcyzy,omitempty"`
	// GTU is a code from "GTU_01" to "GTU_13".
	GTU *string `xml:"GTU,omitempty"`
	// Procedura is a code of a special procedure, for example "WSTO_EE".
	Procedura *string `xml:"Procedura,omitempty"`
	// KursWaluty is the exchange rate that was used to compute the VAT.
	KursWaluty *string `xml:"KursWaluty,omitempty"`
	// StanPrzed is [Tak] on the lines of a corrective invoice that show the state
	// before the correction.
	StanPrzed *string `xml:"StanPrzed,omitempty"`
}

// -------------------------------------------------------------------------
// Annotations
// -------------------------------------------------------------------------

// Adnotacje has the annotations that the VAT Act requires. P_16, P_17, P_18,
// P_18A and P_23 are [Tak] or [Nie].
type Adnotacje struct {
	// P_16 is the cash method.
	P_16 string `xml:"P_16"`
	// P_17 is self-billing.
	P_17 string `xml:"P_17"`
	// P_18 is the reverse charge: the buyer accounts for the VAT.
	P_18 string `xml:"P_18"`
	// P_18A is the mandatory split payment.
	P_18A                string               `xml:"P_18A"`
	Zwolnienie           Zwolnienie           `xml:"Zwolnienie"`
	NoweSrodkiTransportu NoweSrodkiTransportu `xml:"NoweSrodkiTransportu"`
	// P_23 is the simplified procedure for triangular transactions.
	P_23   string `xml:"P_23"`
	PMarzy PMarzy `xml:"PMarzy"`
}

// Zwolnienie tells whether the invoice has exempt supplies: either P_19 with
// one of P_19A, P_19B and P_19C, or P_19N.
type Zwolnienie struct {
	// P_19 is [Tak] if there are exempt supplies.
	P_19 *string `xml:"P_19,omitempty"`
	// P_19A is the provision of the VAT Act, or of an act issued under it.
	P_19A *string `xml:"P_19A,omitempty"`
	// P_19B is the provision of directive 2006/112/EC.
	P_19B *string `xml:"P_19B,omitempty"`
	// P_19C is any other legal basis.
	P_19C *string `xml:"P_19C,omitempty"`
	// P_19N is [Tak] if there are no exempt supplies.
	P_19N *string `xml:"P_19N,omitempty"`
}

// NoweSrodkiTransportu tells whether the invoice is about an intra-Community
// supply of new means of transport: either P_22, P_42_5 and the means of
// transport, or P_22N.
type NoweSrodkiTransportu struct {
	P_22 *string `xml:"P_22,omitempty"`
	// P_42_5 tells whether the duty under art. 42 ust. 5 applies.
	P_42_5               *string                `xml:"P_42_5,omitempty"`
	NowySrodekTransportu []NowySrodekTransportu `xml:"NowySrodekTransportu,omitempty"`
	P_22N                *string                `xml:"P_22N,omitempty"`
}

// NowySrodekTransportu is a new vehicle (P_22B...), vessel (P_22C, P_22C1) or
// aircraft (P_22D, P_22D1).
type NowySrodekTransportu struct {
	// P_22A is the date of its first use.
	P_22A string `xml:"P_22A"`
	// P_NrWierszaNST is the number of the invoice line.
	P_NrWierszaNST uint32 `xml:"P_NrWierszaNST"`
	// P_22BMK is the make, P_22BMD the model, P_22BK the color, P_22BNR the
	// registration number, P_22BRP the year of production.
	P_22BMK *string `xml:"P_22BMK,omitempty"`
	P_22BMD *string `xml:"P_22BMD,omitempty"`
	P_22BK  *string `xml:"P_22BK,omitempty"`
	P_22BNR *string `xml:"P_22BNR,omitempty"`
	P_22BRP *string `xml:"P_22BRP,omitempty"`
	// P_22B is the mileage. At most one of P_22B1 (VIN), P_22B2 (body number),
	// P_22B3 (chassis number) and P_22B4 (frame number) may be set.
	P_22B  *string `xml:"P_22B,omitempty"`
	P_22B1 *string `xml:"P_22B1,omitempty"`
	P_22B2 *string `xml:"P_22B2,omitempty"`
	P_22B3 *string `xml:"P_22B3,omitempty"`
	P_22B4 *string `xml:"P_22B4,omitempty"`
	// P_22BT is the type.
	P_22BT *string `xml:"P_22BT,omitempty"`
	// P_22C is the number of working hours of a vessel, P_22C1 its hull number.
	P_22C  *string `xml:"P_22C,omitempty"`
	P_22C1 *string `xml:"P_22C1,omitempty"`
	// P_22D is the number of working hours of an aircraft, P_22D1 its serial number.
	P_22D  *string `xml:"P_22D,omitempty"`
	P_22D1 *string `xml:"P_22D1,omitempty"`
}

// PMarzy tells whether the invoice is in a margin scheme: either P_PMarzy with
// one of the others, or P_PMarzyN.
type PMarzy struct {
	P_PMarzy *string `xml:"P_PMarzy,omitempty"`
	// P_PMarzy_2 is for tourism services (art. 119).
	P_PMarzy_2 *string `xml:"P_PMarzy_2,omitempty"`
	// P_PMarzy_3_1 is for second-hand goods (art. 120).
	P_PMarzy_3_1 *string `xml:"P_PMarzy_3_1,omitempty"`
	// P_PMarzy_3_2 is for works of art (art. 120).
	P_PMarzy_3_2 *string `xml:"P_PMarzy_3_2,omitempty"`
	// P_PMarzy_3_3 is for collectors' items and antiques (art. 120).
	P_PMarzy_3_3 *string `xml:"P_PMarzy_3_3,omitempty"`
	P_PMarzyN    *string `xml:"P_PMarzyN,omitempty"`
}

// -------------------------------------------------------------------------
// Corrections
// -------------------------------------------------------------------------

// DaneFaKorygowanej identifies a corrected invoice: either by NrKSeF and
// NrKSeFFaKorygowanej or, if it was issued outside KSeF, with NrKSeFN.
type DaneFaKorygowanej struct {
	// DataWystFaKorygowanej is its issue date.
	DataWystFaKorygowanej string `xml:"DataWystFaKorygowanej"`
	// NrFaKorygowanej is its number.
	NrFaKorygowanej string `xml:"NrFaKorygowanej"`
	// NrKSeF is [Tak] if NrKSeFFaKorygowanej has the KSeF number.
	NrKSeF              *string `xml:"NrKSeF,omitempty"`
	NrKSeFFaKorygowanej *string `xml:"NrKSeFFaKorygowanej,omitempty"`
	// NrKSeFN is [Tak] if the invoice was issued outside KSeF.
	NrKSeFN *string `xml:"NrKSeFN,omitempty"`
}

// Podmiot1K is the seller as on the corrected invoice.
type Podmiot1K struct {
	PrefiksPodatnika    *string             `xml:"PrefiksPodatnika,omitempty"`
	DaneIdentyfikacyjne DaneIdentyfikacyjne `xml:"DaneIdentyfikacyjne"`
	Adres               Adres               `xml:"Adres"`
}

// Podmiot2K is a buyer as on the corrected invoice.
type Podmiot2K struct {
	DaneIdentyfikacyjne DaneIdentyfikacyjnePodmiot2 `xml:"DaneIdentyfikacyjne"`
	Adres               *Adres                      `xml:"Adres,omitempty"`
	IDNabywcy           *string                     `xml:"IDNabywcy,omitempty"`
}

// -------------------------------------------------------------------------
// Payment
// -------------------------------------------------------------------------

// Rozliczenie has amounts that are added to or deducted from P_15.
type Rozliczenie struct {
	// Obciazenia are charges, SumaObciazen their sum.
	Obciazenia   []KwotaPowod `xml:"Obciazenia,omitempty"`
	SumaObciazen *string      `xml:"SumaObciazen,omitempty"`
	// Odliczenia are deductions, SumaOdliczen their sum.
	Odliczenia   []KwotaPowod `xml:"Odliczenia,omitempty"`
	SumaOdliczen *string      `xml:"SumaOdliczen,omitempty"`
	// DoZaplaty is the amount to pay, DoRozliczenia an overpaid amount. At most one
	// of them may be set.
	DoZaplaty     *string `xml:"DoZaplaty,omitempty"`
	DoRozliczenia *string `xml:"DoRozliczenia,omitempty"`
}

// KwotaPowod is an amount and the reason for it.
type KwotaPowod struct {
	Kwota string `xml:"Kwota"`
	Powod string `xml:"Powod"`
}

// Platnosc has the terms of payment. An invoice that has been paid has either
// Zaplacono and DataZaplaty, or ZnacznikZaplatyCzesciowej and the payments.
type Platnosc struct {
	// Zaplacono is [Tak] if the invoice has been paid.
	Zaplacono   *string `xml:"Zaplacono,omitempty"`
	DataZaplaty *string `xml:"DataZaplaty,omitempty"`
	// ZnacznikZaplatyCzesciowej is 1 if the invoice has been paid in part, 2 if it
	// has been paid completely in several payments.
	ZnacznikZaplatyCzesciowej *string            `xml:"ZnacznikZaplatyCzesciowej,omitempty"`
	ZaplataCzesciowa          []ZaplataCzesciowa `xml:"ZaplataCzesciowa,omitempty"`
	// TerminPlatnosci lists the due dates.
	TerminPlatnosci []TerminPlatnosci `xml:"TerminPlatnosci,omitempty"`
	// FormaPlatnosci is the payment method, one of the Platnosc constants.
	FormaPlatnosci *string `xml:"FormaPlatnosci,omitempty"`
	// PlatnoscInna is [Tak] for any other method, which OpisPlatnosci describes.
	PlatnoscInna  *string `xml:"PlatnoscInna,omitempty"`
	OpisPlatnosci *string `xml:"OpisPlatnosci,omitempty"`
	// RachunekBankowy lists the bank accounts of the seller.
	RachunekBankowy []RachunekBankowy `xml:"RachunekBankowy,omitempty"`
	// RachunekBankowyFaktora lists the bank accounts of the factor.
	RachunekBankowyFaktora []RachunekBankowy `xml:"RachunekBankowyFaktora,omitempty"`
	Skonto                 *Skonto           `xml:"Skonto,omitempty"`
	// LinkDoPlatnosci is a link for paying online.
	LinkDoPlatnosci *string `xml:"LinkDoPlatnosci,omitempty"`
	// IPKSeF is the KSeF payment identifier.
	IPKSeF *string `xml:"IPKSeF,omitempty"`
}

// ZaplataCzesciowa is a payment for a part of the invoice.
type ZaplataCzesciowa struct {
	KwotaZaplatyCzesciowej string  `xml:"KwotaZaplatyCzesciowej"`
	DataZaplatyCzesciowej  string  `xml:"DataZaplatyCzesciowej"`
	FormaPlatnosci         *string `xml:"FormaPlatnosci,omitempty"`
	PlatnoscInna           *string `xml:"PlatnoscInna,omitempty"`
	OpisPlatnosci          *string `xml:"OpisPlatnosci,omitempty"`
}

// TerminPlatnosci is a due date, or its description.
type TerminPlatnosci struct {
	Termin     *string     `xml:"Termin,omitempty"`
	TerminOpis *TerminOpis `xml:"TerminOpis,omitempty"`
}

// TerminOpis describes a due date, for example 14 days after delivery.
type TerminOpis struct {
	Ilosc               int    `xml:"Ilosc"`
	Jednostka           string `xml:"Jednostka"`
	ZdarzeniePoczatkowe string `xml:"ZdarzeniePoczatkowe"`
}

// RachunekBankowy is a bank account.
type RachunekBankowy struct {
	// NrRB is the complete account number, 10 to 34 characters.
	NrRB  string  `xml:"NrRB"`
	SWIFT *string `xml:"SWIFT,omitempty"`
	// RachunekWlasnyBanku (1 to 3) marks an account that belongs to the bank itself.
	RachunekWlasnyBanku *string `xml:"RachunekWlasnyBanku,omitempty"`
	NazwaBanku          *string `xml:"NazwaBanku,omitempty"`
	OpisRachunku        *string `xml:"OpisRachunku,omitempty"`
}

// Skonto is a discount for early payment.
type Skonto struct {
	WarunkiSkonta  string `xml:"WarunkiSkonta"`
	WysokoscSkonta string `xml:"WysokoscSkonta"`
}

// -------------------------------------------------------------------------
// Terms of the transaction
// -------------------------------------------------------------------------

// WarunkiTransakcji has the terms of the transaction.
type WarunkiTransakcji struct {
	Umowy          []Umowa           `xml:"Umowy,omitempty"`
	Zamowienia     []NumerZamowienia `xml:"Zamowienia,omitempty"`
	NrPartiiTowaru []string          `xml:"NrPartiiTowaru,omitempty"`
	// WarunkiDostawy are the terms of delivery (Incoterms).
	WarunkiDostawy *string `xml:"WarunkiDostawy,omitempty"`
	// KursUmowny and WalutaUmowna are an agreed exchange rate and its currency. They
	// have nothing to do with the exchange rate for VAT.
	KursUmowny   *string     `xml:"KursUmowny,omitempty"`
	WalutaUmowna *string     `xml:"WalutaUmowna,omitempty"`
	Transport    []Transport `xml:"Transport,omitempty"`
	// PodmiotPosredniczacy is [Tak] for a supply by the intermediary of art. 22
	// ust. 2d.
	PodmiotPosredniczacy *string `xml:"PodmiotPosredniczacy,omitempty"`
}

// Umowa is the date and number of a contract.
type Umowa struct {
	DataUmowy *string `xml:"DataUmowy,omitempty"`
	NrUmowy   *string `xml:"NrUmowy,omitempty"`
}

// NumerZamowienia is the date and number of an order.
type NumerZamowienia struct {
	DataZamowienia *string `xml:"DataZamowienia,omitempty"`
	NrZamowienia   *string `xml:"NrZamowienia,omitempty"`
}

// Transport describes how goods are transported.
type Transport struct {
	// RodzajTransportu is 1 sea, 2 rail, 3 road, 4 air, 5 post, 7 fixed
	// installations, 8 inland waterway.
	RodzajTransportu *string `xml:"RodzajTransportu,omitempty"`
	// TransportInny is [Tak] for any other kind, which OpisInnegoTransportu
	// describes.
	TransportInny        *string     `xml:"TransportInny,omitempty"`
	OpisInnegoTransportu *string     `xml:"OpisInnegoTransportu,omitempty"`
	Przewoznik           *Przewoznik `xml:"Przewoznik,omitempty"`
	NrZleceniaTransportu *string     `xml:"NrZleceniaTransportu,omitempty"`
	// OpisLadunku is the kind of cargo, 1 to 20.
	OpisLadunku *string `xml:"OpisLadunku,omitempty"`
	// LadunekInny is [Tak] for any other kind, which OpisInnegoLadunku describes.
	LadunekInny            *string `xml:"LadunekInny,omitempty"`
	OpisInnegoLadunku      *string `xml:"OpisInnegoLadunku,omitempty"`
	JednostkaOpakowania    *string `xml:"JednostkaOpakowania,omitempty"`
	DataGodzRozpTransportu *string `xml:"DataGodzRozpTransportu,omitempty"`
	DataGodzZakTransportu  *string `xml:"DataGodzZakTransportu,omitempty"`
	// WysylkaZ, WysylkaPrzez and WysylkaDo are where the transport starts, passes and
	// ends.
	WysylkaZ     *Adres  `xml:"WysylkaZ,omitempty"`
	WysylkaPrzez []Adres `xml:"WysylkaPrzez,omitempty"`
	WysylkaDo    *Adres  `xml:"WysylkaDo,omitempty"`
}

// Przewoznik is a carrier.
type Przewoznik struct {
	DaneIdentyfikacyjne DaneIdentyfikacyjnePodmiot2 `xml:"DaneIdentyfikacyjne"`
	AdresPrzewoznika    Adres                       `xml:"AdresPrzewoznika"`
}

// -------------------------------------------------------------------------
// Order of an advance payment invoice
// -------------------------------------------------------------------------

// Zamowienie is the order or contract of an advance payment invoice.
type Zamowienie struct {
	// WartoscZamowienia is the value including VAT.
	WartoscZamowienia string             `xml:"WartoscZamowienia"`
	ZamowienieWiersz  []ZamowienieWiersz `xml:"ZamowienieWiersz"`
}

// ZamowienieWiersz is a line of the order. The fields have the same meaning as
// in [FaWiersz].
type ZamowienieWiersz struct {
	NrWierszaZam uint32  `xml:"NrWierszaZam"`
	UU_IDZ       *string `xml:"UU_IDZ,omitempty"`
	P_7Z         *string `xml:"P_7Z,omitempty"`
	IndeksZ      *string `xml:"IndeksZ,omitempty"`
	GTINZ        *string `xml:"GTINZ,omitempty"`
	PKWiUZ       *string `xml:"PKWiUZ,omitempty"`
	CNZ          *string `xml:"CNZ,omitempty"`
	PKOBZ        *string `xml:"PKOBZ,omitempty"`
	P_8AZ        *string `xml:"P_8AZ,omitempty"`
	P_8BZ        *string `xml:"P_8BZ,omitempty"`
	P_9AZ        *string `xml:"P_9AZ,omitempty"`
	P_11NettoZ   *string `xml:"P_11NettoZ,omitempty"`
	P_11VatZ     *string `xml:"P_11VatZ,omitempty"`
	P_12Z        *string `xml:"P_12Z,omitempty"`
	P_12Z_XII    *string `xml:"P_12Z_XII,omitempty"`
	P_12Z_Zal_15 *string `xml:"P_12Z_Zal_15,omitempty"`
	GTUZ         *string `xml:"GTUZ,omitempty"`
	ProceduraZ   *string `xml:"ProceduraZ,omitempty"`
	KwotaAkcyzyZ *string `xml:"KwotaAkcyzyZ,omitempty"`
	StanPrzedZ   *string `xml:"StanPrzedZ,omitempty"`
}

// -------------------------------------------------------------------------
// Footer and attachment
// -------------------------------------------------------------------------

// Stopka is the footer of the invoice.
type Stopka struct {
	// Informacje has at most 3 entries.
	Informacje []Informacje `xml:"Informacje,omitempty"`
	Rejestry   []Rejestry   `xml:"Rejestry,omitempty"`
}

// Informacje is free text in the footer.
type Informacje struct {
	// StopkaFaktury has at most 3500 characters.
	StopkaFaktury *string `xml:"StopkaFaktury,omitempty"`
}

// Rejestry has the numbers of a party in other registers.
type Rejestry struct {
	PelnaNazwa *string `xml:"PelnaNazwa,omitempty"`
	KRS        *string `xml:"KRS,omitempty"`
	REGON      *string `xml:"REGON,omitempty"`
	BDO        *string `xml:"BDO,omitempty"`
}

// Zalacznik is an attachment with additional data.
type Zalacznik struct {
	BlokDanych []BlokDanych `xml:"BlokDanych"`
}

// BlokDanych is a block of data in the attachment.
type BlokDanych struct {
	ZNaglowek *string    `xml:"ZNaglowek,omitempty"`
	MetaDane  []MetaDane `xml:"MetaDane"`
	Tekst     *Tekst     `xml:"Tekst,omitempty"`
	Tabela    []Tabela   `xml:"Tabela,omitempty"`
}

// MetaDane is a key and a value that describe a [BlokDanych].
type MetaDane struct {
	ZKlucz   string `xml:"ZKlucz"`
	ZWartosc string `xml:"ZWartosc"`
}

// Tekst has 1 to 10 paragraphs.
type Tekst struct {
	Akapit []string `xml:"Akapit"`
}

// Tabela is a table in the attachment.
type Tabela struct {
	TMetaDane []TMetaDane    `xml:"TMetaDane,omitempty"`
	Opis      *string        `xml:"Opis,omitempty"`
	TNaglowek NaglowekTabeli `xml:"TNaglowek"`
	Wiersz    []WierszTabeli `xml:"Wiersz"`
	Suma      *SumaTabeli    `xml:"Suma,omitempty"`
}

// TMetaDane is a key and a value that describe a [Tabela].
type TMetaDane struct {
	TKlucz   string `xml:"TKlucz"`
	TWartosc string `xml:"TWartosc"`
}

// NaglowekTabeli is the header of a table with 1 to 20 columns.
type NaglowekTabeli struct {
	Kol []Kolumna `xml:"Kol"`
}

// Kolumna is a column of a table.
type Kolumna struct {
	NKom string `xml:"NKom"`
	// Typ is the type of the values: date, datetime, dec, int, time or txt.
	Typ string `xml:"Typ,attr"`
}

// WierszTabeli is a row of a table.
type WierszTabeli struct {
	WKom []string `xml:"WKom"`
}

// SumaTabeli is the summary row of a table.
type SumaTabeli struct {
	SKom []string `xml:"SKom"`
}
