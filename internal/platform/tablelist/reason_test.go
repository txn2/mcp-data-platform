package tablelist

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReason_KeepsTheWordsOfADatabaseInTheLog(t *testing.T) {
	says, correct := reason("registering the table: dial tcp 10.0.0.4:8080: refused")
	assert.Equal(t, "The connection did not make the table.", says)
	assert.False(t, correct)
}
