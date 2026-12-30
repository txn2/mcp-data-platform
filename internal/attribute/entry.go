package attribute

import (
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/currency"

	"github.com/txn2/mcp-data-platform/internal/attribute/duration"
)

// Entry is one value an item holds for an attribute, as it is stored.
type Entry struct {
	ID          string
	Kind        string
	ItemID      string
	AttributeID string
	Position    int
	// Text is the value in its one canonical form: the text, the date, "true",
	// the option's id, the number in international form, the connection's name.
	// Numbers and amounts leave it empty.
	Text string
	// Number is a number, an amount in the currency's minor units, or a length
	// of time in minutes.
	Number   string
	Currency string
	// Display is the value as it was typed, where that differs from Text.
	Display string
	// Label is the short word beside a contact: Mobile, Office.
	Label string
	SetBy string
	SetAt time.Time
}

// Match is what an equal value has, whatever the case it was typed in, for a
// store to index. A long text has none: it is found by its words.
func (e Entry) Match(typ string) string {
	switch typ {
	case TypeLongText, TypeWhole, TypeNumber, TypeMoney, TypeDuration:
		return ""
	case TypeChoice, TypeDate, TypeYesNo, TypePhone:
		return e.Text
	}
	return strings.ToLower(e.Text)
}

// Amount is money as a caller reads and writes it.
type Amount struct {
	Amount   json.Number `json:"amount" example:"185.00"`
	Currency string      `json:"currency" example:"USD"`
}

// Choice is an option a picker shows.
type Choice struct {
	Key   string `json:"key" example:"priority"`
	Label string `json:"label" example:"Priority"`
}

// ValueView is one value: in the JSON form its type has, and as it is shown.
type ValueView struct {
	ID    string `json:"id,omitempty" example:"atv_91b2"`
	Value any    `json:"value" swaggertype:"string" example:"ACME-2041"`
	Text  string `json:"text" example:"ACME-2041"`
	Label string `json:"label,omitempty" example:"Mobile"`
	// Retired is an option that is no longer offered.
	Retired bool `json:"retired,omitempty"`
	// Hidden is a connection the reader does not see: it reads as set, without
	// its name.
	Hidden bool `json:"hidden,omitempty"`
	// Left is a person whose access to the platform was taken away (#3328).
	Left bool `json:"left,omitempty"`
	// ByID says a portal address names the value by its id.
	ByID bool `json:"by_id,omitempty"`
}

// minorDigits is how many digits a currency has after its decimal point.
func minorDigits(code string) (int, bool) {
	unit, err := currency.ParseISO(code)
	if err != nil {
		return 0, false
	}
	digits, _ := currency.Standard.Rounding(unit)
	return digits, true
}

// major is an amount in minor units written in major ones: 18500 of a
// currency with two digits is 185.00.
func major(minor, code string) string {
	digits, _ := minorDigits(code)
	n, ok := new(big.Rat).SetString(minor)
	if !ok {
		return minor
	}
	scale := new(big.Int).Exp(big.NewInt(decimalBase), big.NewInt(int64(digits)), nil)
	return n.Quo(n, new(big.Rat).SetInt(scale)).FloatString(digits)
}

const decimalBase = 10

// typed is the entry as a caller reads it, in the JSON form its type has.
func (e Entry) typed(a *Attribute) any {
	switch a.Type {
	case TypeWhole, TypeNumber:
		return json.Number(e.Number)
	case TypeDuration:
		return e.duration()
	case TypeMoney:
		return Amount{Amount: json.Number(major(e.Number, e.Currency)), Currency: e.Currency}
	case TypeYesNo:
		return e.Text == yes
	case TypeChoice:
		if o := a.optionByID(e.Text); o != nil {
			return o.Key
		}
	}
	return e.Text
}

// shown is the entry as a person reads it.
func (e Entry) shown(a *Attribute) string {
	switch a.Type {
	case TypeWhole, TypeNumber:
		return strings.TrimSpace(e.Number + " " + a.Unit)
	case TypeDuration:
		return e.duration()
	case TypeMoney:
		return major(e.Number, e.Currency) + " " + e.Currency
	case TypeYesNo:
		if e.Text == yes {
			return "Yes"
		}
		return "No"
	case TypeChoice:
		if o := a.optionByID(e.Text); o != nil {
			return o.Label
		}
	}
	if e.Display != "" {
		return e.Display
	}
	return e.Text
}

// duration is a length of time as it is shown, which is also a form it is typed
// in: a caller that sends back what it read changes nothing.
func (e Entry) duration() string {
	minutes, _ := strconv.Atoi(e.Number)
	return duration.Text(minutes)
}

// The stored forms of yes and no.
const (
	yes = "true"
	no  = "false"
)
