package attribute

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/attribute/duration"
)

const (
	maxText     = 500
	maxLongText = 10000
	maxLabel    = 40
	// maxEntries is the most values one item holds for one attribute.
	maxEntries = 50
)

var (
	wholeForm  = regexp.MustCompile(`^[+-]?\d{1,18}$`)
	numberForm = regexp.MustCompile(`^[+-]?\d{1,18}(\.\d{1,9})?$`)
	phoneForm  = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)
	// phoneMarks are what people put between a phone number's digits.
	phoneMarks = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "", "/", "", "\u00a0", "")
)

// decoded is raw as plain JSON values, a number kept as it was written.
func decoded(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("read attributes: %w", err)
	}
	return v, nil
}

// entries reads what a caller sends for one attribute: one value, a list of
// them, or null, "" or [] to clear it. held are the entries the item has now:
// a retired option it holds may stay.
func entries(a *Attribute, v any, held []Entry) ([]Entry, error) {
	list, several := v.([]any)
	if !several {
		list = []any{v}
	}
	out := []Entry{}
	for _, one := range list {
		e, ok, err := entryOf(a, one, held)
		if err != nil {
			return nil, err
		}
		if ok && !slices.ContainsFunc(out, func(o Entry) bool { return sameValue(o, e) }) {
			e.AttributeID, e.Position = a.ID, len(out)
			out = append(out, e)
		}
	}
	if len(out) > 1 && !a.Multiple {
		return nil, refused(a.Label + " holds one value")
	}
	if len(out) > maxEntries {
		return nil, refused(fmt.Sprintf("%s holds at most %d values", a.Label, maxEntries))
	}
	return out, nil
}

// sameValue reports whether two entries are one value, whatever their labels.
func sameValue(a, b Entry) bool {
	return a.Text == b.Text && a.Number == b.Number && a.Currency == b.Currency
}

// entryOf reads one entry, ok false for an empty one. A labeled entry is
// {"value": ..., "label": "Mobile"}.
func entryOf(a *Attribute, v any, held []Entry) (Entry, bool, error) {
	label := ""
	if m, isMap := v.(map[string]any); isMap {
		if inner, named := m["value"]; named {
			if err := onlyKeys(a, m, "value", fieldLabel); err != nil {
				return Entry{}, false, err
			}
			label, _ = m[fieldLabel].(string)
			v = inner
		}
	}
	label = strings.TrimSpace(label)
	if label != "" && !slices.Contains(labeledTypes, a.Type) {
		return Entry{}, false, refused(a.Label + " takes no label beside its value")
	}
	if len([]rune(label)) > maxLabel {
		return Entry{}, false, refused(fmt.Sprintf("%s: a label is at most %d characters", a.Label, maxLabel))
	}
	if empty(v) {
		return Entry{}, false, nil
	}
	e, err := parse(a, v, held)
	e.Label = label
	return e, err == nil, err
}

func onlyKeys(a *Attribute, m map[string]any, allowed ...string) error {
	for k := range m {
		if !slices.Contains(allowed, k) {
			return refused(fmt.Sprintf("%s: an entry is {%q: ..., %q: ...}", a.Label, allowed[0], allowed[1]))
		}
	}
	return nil
}

func empty(v any) bool {
	s, isText := v.(string)
	return v == nil || (isText && strings.TrimSpace(s) == "")
}

// parser reads one value of a type; the sentence of a refusal says the form
// the type takes, after the attribute's label.
type parser func(a *Attribute, s string) (Entry, string)

// parsers are the types read from one line of text.
var parsers = map[string]parser{
	TypeText:       parseText,
	TypeLongText:   parseLongText,
	TypeWhole:      parseWhole,
	TypeNumber:     parseNumber,
	TypeDuration:   parseDuration,
	TypeYesNo:      parseYesNo,
	TypeDate:       parseDate,
	TypeEmail:      parseEmail,
	TypePhone:      parsePhone,
	TypeLink:       parseLink,
	TypePerson:     parsePerson,
	TypeConnection: parseText,
}

// parse reads one value against the attribute's type.
func parse(a *Attribute, v any, held []Entry) (Entry, error) {
	if a.Type == TypeMoney {
		return parseMoney(a, v)
	}
	s, ok := scalar(v)
	if !ok {
		return Entry{}, refused(a.Label + " takes one value, not an object")
	}
	if a.Type == TypeChoice {
		return parseChoice(a, s, held)
	}
	p, known := parsers[a.Type]
	if !known {
		return Entry{}, refused(a.Label + " has a type this version does not read")
	}
	e, says := p(a, s)
	if says != "" {
		return Entry{}, refused(a.Label + says)
	}
	return e, nil
}

// floatBits is the size of a decoded JSON number.
const floatBits = 64

// scalar is a JSON string, number or boolean as text.
func scalar(v any) (text string, ok bool) {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t), true
	case json.Number:
		return t.String(), true
	case float64:
		return strconv.FormatFloat(t, 'f', -1, floatBits), true
	case bool:
		return strconv.FormatBool(t), true
	}
	return "", false
}

func parseText(_ *Attribute, s string) (e Entry, says string) {
	if len([]rune(s)) > maxText || strings.ContainsAny(s, "\r\n") {
		return Entry{}, fmt.Sprintf(" is one line of at most %d characters", maxText)
	}
	return Entry{Text: s}, ""
}

func parseLongText(_ *Attribute, s string) (e Entry, says string) {
	if len([]rune(s)) > maxLongText {
		return Entry{}, fmt.Sprintf(" is at most %d characters", maxLongText)
	}
	return Entry{Text: s}, ""
}

func parseWhole(a *Attribute, s string) (e Entry, says string) {
	s = withoutUnit(a, s)
	if !wholeForm.MatchString(s) {
		return Entry{}, " is a whole number"
	}
	return Entry{Number: decimal(s)}, ""
}

func parseNumber(a *Attribute, s string) (e Entry, says string) {
	s = withoutUnit(a, s)
	if !numberForm.MatchString(s) {
		return Entry{}, " is a number, such as 12.5"
	}
	return Entry{Number: decimal(s)}, ""
}

// parseDuration reads 1h 30m, 1.5h, 90m or 1:30 as whole minutes. A number
// with no unit is refused: it could be hours or minutes.
func parseDuration(_ *Attribute, s string) (e Entry, says string) {
	minutes, err := duration.Parse(s)
	if err != nil {
		return Entry{}, " is a length of time: " + err.Error()
	}
	return Entry{Number: strconv.Itoa(minutes)}, ""
}

// withoutUnit is s without the attribute's unit written after the number.
func withoutUnit(a *Attribute, s string) string {
	if a.Unit == "" {
		return s
	}
	return strings.TrimSpace(strings.TrimSuffix(s, a.Unit))
}

// decimal is a checked number in one form: 007.50 is 7.5.
func decimal(s string) string {
	n, _ := new(big.Rat).SetString(s)
	if n.IsInt() {
		return n.Num().String()
	}
	return strings.TrimRight(n.FloatString(maxDecimals), "0")
}

const maxDecimals = 9

func parseYesNo(_ *Attribute, s string) (e Entry, says string) {
	switch strings.ToLower(s) {
	case yes, "yes":
		return Entry{Text: yes}, ""
	case no, "no":
		return Entry{Text: no}, ""
	}
	return Entry{}, " is yes or no"
}

func parseDate(_ *Attribute, s string) (e Entry, says string) {
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return Entry{}, " is a date written YYYY-MM-DD"
	}
	return Entry{Text: s}, ""
}

func parseEmail(_ *Attribute, s string) (e Entry, says string) {
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Name != "" || addr.Address != s || len(s) > maxText {
		return Entry{}, " is an email address"
	}
	local, domain, _ := strings.Cut(s, "@")
	if !strings.Contains(domain, ".") {
		return Entry{}, " is an email address"
	}
	return Entry{Text: local + "@" + strings.ToLower(domain)}, ""
}

func parsePhone(_ *Attribute, s string) (e Entry, says string) {
	number := phoneMarks.Replace(s)
	if !phoneForm.MatchString(number) {
		return Entry{}, ": start with + and the country code"
	}
	return Entry{Text: number, Display: s}, ""
}

func parseLink(_ *Attribute, s string) (e Entry, says string) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(s) > maxText {
		return Entry{}, " is an https address"
	}
	return Entry{Text: s}, ""
}

func parsePerson(_ *Attribute, s string) (e Entry, says string) {
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || len(s) > maxText {
		return Entry{}, " is a person's email address"
	}
	return Entry{Text: strings.ToLower(s)}, ""
}

// parseChoice reads an option by its key, its label or an alias. A retired
// option is refused unless the item already holds it.
func parseChoice(a *Attribute, s string, held []Entry) (Entry, error) {
	o := a.option(s)
	if o != nil && o.Retired && !slices.ContainsFunc(held, func(e Entry) bool { return e.Text == o.ID }) {
		return Entry{}, refused(fmt.Sprintf("%s no longer offers that option; it is one of: %s", a.Label, offered(a)))
	}
	if o == nil {
		return Entry{}, refused(fmt.Sprintf("%s is one of: %s", a.Label, offered(a)))
	}
	return Entry{Text: o.ID}, nil
}

// offered names the options a choice offers now.
func offered(a *Attribute) string {
	labels := []string{}
	for _, o := range a.Options {
		if !o.Retired {
			labels = append(labels, o.Label)
		}
	}
	return strings.Join(labels, ", ")
}

// parseMoney reads {"amount": 185, "currency": "USD"} or "185.00 USD".
func parseMoney(a *Attribute, v any) (Entry, error) {
	amount, code, ok := moneyParts(v)
	if !ok {
		return Entry{}, refused(a.Label + ` is an amount and a currency, such as {"amount": "185.00", "currency": "USD"}`)
	}
	if code == "" {
		return Entry{}, refused(a.Label + " needs a currency, such as USD")
	}
	code = strings.ToUpper(code)
	digits, known := minorDigits(code)
	if !known {
		return Entry{}, refused(a.Label + " needs a currency by its three-letter code, such as USD")
	}
	if !numberForm.MatchString(amount) {
		return Entry{}, refused(a.Label + " is an amount, such as 185.00")
	}
	n, _ := new(big.Rat).SetString(amount)
	n.Mul(n, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(decimalBase), big.NewInt(int64(digits)), nil)))
	if !n.IsInt() {
		return Entry{}, refused(fmt.Sprintf("%s: %s amounts have at most %d decimals", a.Label, code, digits))
	}
	return Entry{Number: n.Num().String(), Currency: code}, nil
}

// moneyParts is the amount and the currency of either form.
func moneyParts(v any) (amount, code string, ok bool) {
	if m, isMap := v.(map[string]any); isMap {
		amount, ok = scalar(m["amount"])
		code, _ = m["currency"].(string)
		return amount, strings.TrimSpace(code), ok && len(m) <= 2
	}
	s, ok := scalar(v)
	if !ok {
		return "", "", false
	}
	amount, code, _ = strings.Cut(s, " ")
	return amount, strings.TrimSpace(code), true
}
