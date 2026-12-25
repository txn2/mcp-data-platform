package handlerfacts

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAsksApproval(t *testing.T) {
	assert.Equal(t, AsksYes, AsksApproval("def main(run):\n    platform.require_approved(run.data[\"ref\"])\n"))
	assert.Equal(t, AsksNo, AsksApproval("# platform.require_approved(\"x\")\ndef main(run):\n    print(\"require_approved\")\n"))
	assert.Equal(t, AsksLibrary, AsksApproval("load(\"checks\", \"check\")\ndef main(run):\n    check(run)\n"))
	assert.Equal(t, AsksYes, AsksApproval("load(\"checks\", \"check\")\ndef main(run):\n    platform.require_approved(\"x\")\n"))
	assert.Equal(t, AsksNo, AsksApproval("def main(:"))
}
