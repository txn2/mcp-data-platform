package epform

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// #3534: a sending makes one submission, another person's or another form's
// another one, and nobody without the key can tell which.
func TestSendID(t *testing.T) {
	key, send := []byte("0123456789abcdef0123456789abcdef"), "a-random-text-of-the-page"
	id := SendID(key, "contact", "ann", send, "h")
	assert.Len(t, id, 32)
	assert.Equal(t, id, SendID(key, "contact", "ann", send, "h"))
	for name, other := range map[string]string{
		"another form":   SendID(key, "signup", "ann", send, "h"),
		"another person": SendID(key, "contact", "bob", send, "h"),
		"another text":   SendID(key, "contact", "ann", send+"x", "h"),
		"another key":    SendID([]byte("another"), "contact", "ann", send, "h"),
		"other answers":  SendID(key, "contact", "ann", send, "i"),
	} {
		assert.NotEqual(t, id, other, name)
	}
	assert.Empty(t, SendID(key, "contact", "ann", "", "h"))
	assert.Empty(t, SendID(key, "contact", "ann", "short", "h"))
	assert.Empty(t, SendID(key, "contact", "ann", strings.Repeat("x", maxSend+1), "h"))
	assert.Empty(t, SendID(nil, "contact", "ann", send, "h"))
}

// Answers are the same whenever the person's own are: a hidden field is the
// form's, and may be another one each time the form is shown.
func TestSpec_Answers(t *testing.T) {
	spec := Spec{Fields: []Field{{Name: "name", Type: TypeText}, {Name: "seen", Type: TypeHidden}, {Name: "photo", Type: TypeFile}}}
	photo := []Upload{{Field: "photo", Name: "a.png", Data: []byte("one")}}
	first := spec.Answers(map[string]any{"name": "Ann", "seen": "10:00"}, photo)
	assert.Equal(t, first, spec.Answers(map[string]any{"name": "Ann", "seen": "10:05"}, photo))
	assert.NotEqual(t, first, spec.Answers(map[string]any{"name": "Bea", "seen": "10:00"}, photo))
	assert.NotEqual(t, first, spec.Answers(map[string]any{"name": "Ann", "seen": "10:00"}, []Upload{{Field: "photo", Name: "a.png", Data: []byte("two")}}))
}

func TestSendNumber(t *testing.T) {
	assert.Equal(t, "7F3A-21C9", SendNumber("7f3a21c9ffee00112233445566778899"))
	assert.Empty(t, SendNumber(""))
	assert.Empty(t, SendNumber("7f3a"))
}
