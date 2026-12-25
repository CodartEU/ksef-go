package fa3

import (
	"fmt"
	"strings"
)

// ErrorCode classifies a [FieldError].
type ErrorCode string

const (
	// CodeRequired means that a value is missing.
	CodeRequired ErrorCode = "required"
	// CodeInvalid means that the schema refuses a value, or that a check digit is
	// wrong.
	CodeInvalid ErrorCode = "invalid"
	// CodeUnsupported means that the schema allows a value, but the builder does not
	// support it.
	CodeUnsupported ErrorCode = "unsupported"
	// CodeConflict means that a value contradicts another one.
	CodeConflict ErrorCode = "conflict"
	// CodeMismatch means that an amount differs from the computed one.
	CodeMismatch ErrorCode = "mismatch"
)

// FieldError is a single problem of an invoice.
type FieldError struct {
	// Field is the path of the element in the FA(3) schema, for example
	// "Fa/FaWiersz/P_11". The totals passed to [InvoiceBuilder.ExpectTotals] are
	// "ExpectedTotals/Net", "ExpectedTotals/VAT" and "ExpectedTotals/Gross".
	Field string
	// Line is the number of the invoice line (NrWierszaFa, starting with 1), or 0 if
	// the problem is not about a line. [InvoiceBuilder.CorrectItem] adds two lines.
	Line int
	// Code classifies the problem.
	Code ErrorCode
	// Message describes the problem in English. It does not repeat the value.
	Message string
	// Given and Computed are the two amounts of a [CodeMismatch].
	Given, Computed string
}

func (e FieldError) String() string {
	if e.Line != 0 {
		return fmt.Sprintf("%s (line %d): %s", e.Field, e.Line, e.Message)
	}
	return e.Field + ": " + e.Message
}

// ValidationError has everything that is wrong with an invoice. Get it with
// [errors.As].
type ValidationError struct {
	Errors []FieldError
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	messages := make([]string, len(e.Errors))
	for i, fieldError := range e.Errors {
		messages[i] = fieldError.String()
	}
	return "fa3: invalid invoice: " + strings.Join(messages, "; ")
}
