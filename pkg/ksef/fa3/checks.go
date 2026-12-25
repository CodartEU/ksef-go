package fa3

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits of the schema.
const (
	maxText        = 256 // TZnakowy
	maxLongText    = 512 // TZnakowy512
	maxGLN         = 13
	maxID          = 50
	minBankAccount = 10
	maxBankAccount = 34
	maxLines       = 10_000
	firstDate      = "2006-01-01" // TDataT
	firstDueDate   = "2016-07-01" // TData
	lastDate       = "2050-01-01"
)

var (
	nipPattern         = regexp.MustCompile(`^[1-9]((\d[1-9])|([1-9]\d))\d{7}$`) // TNrNIP
	euVATNumberPattern = regexp.MustCompile(`^[0-9A-Z+*]{1,12}$`)                // TNrVatUE
	ksefNumberPattern  = regexp.MustCompile(                                     // TNumerKSeF
		`^([1-9]((\d[1-9])|([1-9]\d))\d{7}|M\d{9}|[A-Z]{3}\d{7})` +
			`-(20[2-9][0-9]|2[1-9][0-9]{2}|[3-9][0-9]{3})(0[1-9]|1[0-2])(0[1-9]|[1-2][0-9]|3[0-1])` +
			`-([0-9A-F]{6})-?([0-9A-F]{6})-([0-9A-F]{2})$`)
)

// checker collects the problems of an invoice.
type checker struct {
	errs []FieldError
}

func (c *checker) add(code ErrorCode, field string, line int, message string) {
	c.errs = append(c.errs, FieldError{Code: code, Field: field, Line: line, Message: message})
}

func (c *checker) required(field string, line int) {
	c.add(CodeRequired, field, line, "is required")
}

// optionalText checks a text and returns it without redundant whitespace, which
// does not count in the schema. A blank text is missing.
func (c *checker) optionalText(field string, line int, s string, maxLength int) *string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}), " ")
	switch {
	case s == "":
		return nil
	case !isXMLText(s):
		c.add(CodeInvalid, field, line, "has characters that are not allowed in XML")
	case utf8.RuneCountInString(s) > maxLength:
		c.add(CodeInvalid, field, line, fmt.Sprintf("must not have more than %d characters", maxLength))
	}
	return &s
}

func (c *checker) text(field string, line int, s string, maxLength int) string {
	text := c.optionalText(field, line, s, maxLength)
	if text == nil {
		c.required(field, line)
		return ""
	}
	return *text
}

// isXMLText reports whether s only has characters that XML 1.0 allows.
// encoding/xml would replace others without an error.
func isXMLText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return r < ' ' && r != '\t' && r != '\n' && r != '\r' || r == '\uFFFE' || r == '\uFFFF'
	})
}

// decimal checks a decimal string and returns its value, or nil if it is
// missing or invalid.
func (c *checker) decimal(field string, line int, s string, pattern *regexp.Regexp) *big.Rat {
	if s == "" {
		return nil
	}
	if !pattern.MatchString(s) {
		c.add(CodeInvalid, field, line, "must be a decimal number like 1234.50 with not too many digits")
		return nil
	}
	x, _ := new(big.Rat).SetString(s)
	return x
}

func (c *checker) date(field string, t time.Time, first string) string {
	if t.IsZero() {
		c.required(field, 0)
		return ""
	}
	s := t.Format(time.DateOnly)
	if len(s) != len(first) || s < first || s > lastDate {
		c.add(CodeInvalid, field, 0, fmt.Sprintf("must be between %s and %s", first, lastDate))
	}
	return s
}

func (c *checker) code(field, s, codes, message string) string {
	switch {
	case s == "":
		c.required(field, 0)
	case !isCode(codes, s):
		c.add(CodeInvalid, field, 0, message)
	}
	return s
}

func (c *checker) nip(field, s string) string {
	switch {
	case s == "":
		c.required(field, 0)
	case !nipPattern.MatchString(s):
		c.add(CodeInvalid, field, 0, "must be a NIP: 10 digits without prefix or separators")
	case !hasNIPCheckDigit(s):
		c.add(CodeInvalid, field, 0, "is not a NIP: the check digit is wrong")
	}
	return s
}

// hasNIPCheckDigit checks the last of the 10 digits of nip.
func hasNIPCheckDigit(nip string) bool {
	const modulus = 11
	sum := 0
	for i, weight := range [...]int{6, 5, 7, 2, 3, 4, 5, 6, 7} {
		sum += weight * int(nip[i]-'0')
	}
	return sum%modulus == int(nip[9]-'0') // there is no NIP with remainder 10
}

func (c *checker) address(field string, a Adres) Adres {
	return Adres{
		KodKraju: c.code(field+"/KodKraju", a.KodKraju, countryCodes, notCountry),
		AdresL1:  c.text(field+"/AdresL1", 0, a.AdresL1, maxLongText),
		AdresL2:  c.optionalText(field+"/AdresL2", 0, deref(a.AdresL2), maxLongText),
		GLN:      c.optionalText(field+"/GLN", 0, deref(a.GLN), maxGLN),
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
