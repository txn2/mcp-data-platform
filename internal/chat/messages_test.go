package chat

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A message that came after the end of the chat was read and before its messages were
// is answered once: the next question starts after it.
func TestWhereToReadOnFrom(t *testing.T) {
	to := func(seqs ...int64) (rows []stored) {
		for _, seq := range seqs {
			rows = append(rows, stored{seq: seq})
		}
		return rows
	}
	for name, tc := range map[string]struct {
		end  int64
		rows []stored
		more bool
		want int64
	}{
		"nothing new":                         {end: 7, want: 7},
		"the last one is the reader's own":    {end: 9, rows: to(7, 8), want: 9},
		"one came while they were being read": {end: 9, rows: to(8, 10), want: 10},
		"there are more than are answered":    {end: 90, rows: to(8, 10), more: true, want: 10},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, tc.want, readOnFrom(tc.end, tc.rows, tc.more)) })
	}
}
