// Package awsanswer reads what an AWS service says of a request it did not carry
// out, and which setting of the connection that names (#3754): the key, the
// region, the service or the clock.
package awsanswer

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

// readLimit is how much of an answer is read to find what AWS says.
const readLimit = 64 << 10

// maxSaid is the most characters of AWS's words that are passed on.
const maxSaid = 400

// causes are the settings AWS names, by its words. A clock comes first: its code
// is the one of a wrong key.
var causes = []struct {
	sign  *regexp.Regexp
	cause string
}{
	{
		regexp.MustCompile(`(?i)signature expired|signature not yet current|RequestTimeTooSkewed|RequestExpired`),
		"the clock of the platform and the clock of AWS are too far apart, so the keys may be right: correct the time of the platform's server",
	},
	{regexp.MustCompile(`(?i)scoped to a valid region|region '[^']*' is wrong|PermanentRedirect`), "aws_region is not the region of this service"},
	{regexp.MustCompile(`(?i)scoped to (the )?correct service|service '[^']*' is wrong|incorrect service`), "aws_service is not the name this service has in a signature"},
	{
		regexp.MustCompile(`(?i)InvalidAccessKeyId|InvalidClientTokenId|UnrecognizedClient|security token included in the request is invalid`),
		"AWS does not know aws_access_key_id, or the key is not active",
	},
	{regexp.MustCompile(`(?i)SignatureDoesNotMatch|InvalidSignature|request signature we calculated does not match`), "aws_secret_access_key does not match aws_access_key_id"},
}

// Read returns what an answer says of a request: the service's code and message,
// and which setting of the connection they say is wrong, empty when the service
// took the signature or said nothing about it. Of a longer answer only
// the start is read, and of AWS's words only the ones that say what is wrong:
// what follows may repeat the request.
func Read(status int, header http.Header, body io.Reader) (said, cause string) {
	if status < http.StatusMultipleChoices {
		return "", ""
	}
	raw, _ := io.ReadAll(io.LimitReader(body, readLimit))
	code, message := readXML(raw)
	if code == "" && message == "" {
		code, message = readJSON(raw)
	}
	if code == "" {
		code, _, _ = strings.Cut(header.Get("X-Amzn-Errortype"), ":")
	}
	if _, after, ok := strings.CutLast(code, "#"); ok {
		code = after
	}
	said = tidy(strings.TrimPrefix(code+": "+message, ": "))
	said = strings.TrimSuffix(said, ":")
	for _, c := range causes {
		if c.sign.MatchString(said) {
			return said, c.cause
		}
	}
	return said, ""
}

// readXML reads the answer of a file store, and the one of the services with a
// query protocol, which wraps the same two elements.
func readXML(raw []byte) (code, message string) {
	var answer struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
		Error   struct {
			Code    string `xml:"Code"`
			Message string `xml:"Message"`
		} `xml:"Error"`
		Errors struct {
			Error struct {
				Code    string `xml:"Code"`
				Message string `xml:"Message"`
			} `xml:"Error"`
		} `xml:"Errors"`
	}
	if xml.Unmarshal(raw, &answer) != nil {
		return "", ""
	}
	return first(answer.Code, answer.Error.Code, answer.Errors.Error.Code), first(answer.Message, answer.Error.Message, answer.Errors.Error.Message)
}

// readJSON reads the answer of every other service. Names match in any case, so
// "Message" is read too.
func readJSON(raw []byte) (code, message string) {
	type said struct {
		Type      string `json:"__type"`
		Code      string `json:"code"`
		ErrorType string `json:"errorType"`
		Message   string `json:"message"`
	}
	var answer struct {
		said
		Errors []said `json:"errors"`
	}
	if json.Unmarshal(raw, &answer) != nil {
		return "", ""
	}
	one := answer.said
	if one.Message == "" && len(answer.Errors) > 0 {
		one = answer.Errors[0]
	}
	return first(one.Type, one.Code, one.ErrorType), one.Message
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// tidy is a text on one line, up to where AWS writes out the request that it
// expected.
func tidy(text string) string {
	for _, end := range []string{"The Canonical String", "The String-to-Sign"} {
		text, _, _ = strings.Cut(text, end)
	}
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(text); len(r) > maxSaid {
		return string(r[:maxSaid]) + "…"
	}
	return text
}
