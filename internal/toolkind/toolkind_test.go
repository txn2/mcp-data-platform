package toolkind

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKinds(t *testing.T) {
	assert.Equal(t, "Knowledge", Name(Of("memory")))
	assert.Equal(t, "Platform", Name(Of("")))
	assert.Equal(t, "Databases", Name(Of("trino")))
	assert.Equal(t, "new_kind", Name(Of("new_kind")), "one nothing here knows keeps its own name")
	assert.Less(t, Order("search"), Order("trino"))
	assert.Equal(t, len(All), Order("new_kind"))
}
