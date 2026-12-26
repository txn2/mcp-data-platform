package epform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// SendHeader names a sending of a form: a random text the page makes for one
// set of answers and sends again with the same ones, so that answers sent twice
// count once (#3534).
const SendHeader = "X-Form-Send"

const (
	// minSend and maxSend bound what names a sending.
	minSend = 16
	maxSend = 100
	// sendIDBytes is how many bytes of the hash name a submission.
	sendIDBytes = 16
)

// SendState is what is known of a sending.
type SendState int

// The states: it is new and may run, it is being answered now, it arrived, or
// form_submit accepted it and it was not stored.
const (
	SendFresh SendState = iota
	SendRunning
	SendArrived
	SendAccepted
)

// Sending is what is known of a sending when it is begun.
type Sending struct {
	State SendState
	// Received is when it was first sent, the time its submission carries.
	Received time.Time
	// Began is when this try began, which tells its end from another try's.
	Began time.Time
}

// SendID is the submission a sending makes, "" when send is no name of one. The key
// keeps a submission's id from being chosen by who sends it, sender keeps one
// person's sending apart from another's, and answers (Answers) keeps answers that
// were changed apart from those that were sent before.
func SendID(key []byte, endpoint, sender, send, answers string) string {
	if len(send) < minSend || len(send) > maxSend || len(key) == 0 {
		return ""
	}
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte("form-send-v2\x00" + endpoint + "\x00" + sender + "\x00" + send + "\x00" + answers))
	return hex.EncodeToString(m.Sum(nil)[:sendIDBytes])
}

// Answers is a hash of what a person answered: the checked values and the files'
// contents. A hidden field is the form's own and may differ each time it is shown.
func (s Spec) Answers(values map[string]any, files []Upload) string {
	own := map[string]any{}
	for _, f := range s.Fields {
		if f.Type != TypeHidden {
			own[f.Name] = values[f.Name]
		}
	}
	h := sha256.New()
	_ = json.NewEncoder(h).Encode(own)
	for _, u := range files {
		sum := sha256.Sum256(u.Data)
		_, _ = h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// SendNumber is the number a person is told for the submission id: its start, such
// as 7F3A-21C9, so whoever reads the submissions finds it.
func SendNumber(id string) string {
	const half, whole = 4, 8
	if len(id) < whole {
		return ""
	}
	n := strings.ToUpper(id[:whole])
	return n[:half] + "-" + n[half:]
}
