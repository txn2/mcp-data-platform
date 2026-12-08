package releasepolicy

import (
	"errors"
	"testing"
)

func TestCheck(t *testing.T) {
	for _, v := range Choices() {
		if err := Check(v); err != nil {
			t.Errorf("Check(%q) = %v", v, err)
		}
	}
	for _, v := range []string{"", "Anyone", "nobody"} {
		if Check(v) == nil {
			t.Errorf("Check(%q) accepted", v)
		}
	}
}

func TestMayChange(t *testing.T) {
	tests := []struct {
		from, to     string
		admin, agent bool
		want         error
	}{
		{People, Anyone, true, false, nil},
		{People, Anyone, true, true, ErrNotAgent},
		{People, Anyone, false, true, ErrNotAgent},
		{People, Anyone, false, false, ErrNotAdmin},
		{"", Anyone, false, false, ErrNotAdmin},
		{Anyone, Anyone, false, true, nil},
		{Anyone, People, false, true, nil},
		{People, People, false, true, nil},
	}
	for _, tt := range tests {
		if err := MayChange(tt.from, tt.to, tt.admin, tt.agent); !errors.Is(err, tt.want) {
			t.Errorf("MayChange(%q, %q, admin %v, agent %v) = %v, want %v", tt.from, tt.to, tt.admin, tt.agent, err, tt.want)
		}
	}
}
