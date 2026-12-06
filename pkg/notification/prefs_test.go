package notification

import (
	"maps"
	"strings"
	"testing"
)

func TestDefaultPrefs(t *testing.T) {
	p := DefaultPrefs("a@b.io")
	if p.Email != "a@b.io" {
		t.Errorf("email not set: %+v", p)
	}
	for _, c := range EmailCategories {
		if p.ModeFor(c) != ModeImmediate {
			t.Errorf("%s defaults to %q, want immediate", c, p.ModeFor(c))
		}
	}
	if len(p.Categories) != len(EmailCategories) {
		t.Errorf("defaults name %d categories, want %d", len(p.Categories), len(EmailCategories))
	}
}

// TestPrefsUpdate_Apply pins the partial-write rule every store relies on: a
// named category overwrites, an unnamed one keeps its value. A store that
// reimplemented this could silently reset the categories a user did not
// mention in their request.
func TestPrefsUpdate_Apply(t *testing.T) {
	partial := DefaultPrefs("a@b.io")
	PrefsUpdate{Categories: map[string]string{CategoryComment: ModeDaily, CategoryShare: ModeOff}}.Apply(&partial)
	if partial.ModeFor(CategoryComment) != ModeDaily || partial.ModeFor(CategoryShare) != ModeOff {
		t.Errorf("named categories not written: %+v", partial.Categories)
	}
	if partial.ModeFor(CategoryMention) != ModeImmediate {
		t.Errorf("unnamed categories must keep their value: %+v", partial.Categories)
	}

	untouched := DefaultPrefs("a@b.io")
	PrefsUpdate{}.Apply(&untouched)
	if !maps.Equal(untouched.Categories, DefaultPrefs("a@b.io").Categories) {
		t.Errorf("empty update changed prefs: %+v", untouched)
	}

	// Apply fills a sparse stored map before writing, so it never panics on
	// a nil map and never drops a category.
	sparse := Prefs{}
	PrefsUpdate{Categories: map[string]string{CategoryAlert: ModeOff}}.Apply(&sparse)
	if len(sparse.Categories) != len(EmailCategories) || sparse.ModeFor(CategoryAlert) != ModeOff {
		t.Errorf("sparse prefs after apply: %+v", sparse.Categories)
	}
}

func TestPrefs_AccountIsAlwaysEmailed(t *testing.T) {
	off := Prefs{Categories: AllCategories(ModeOff).Categories}
	if !off.AllOff() {
		t.Error("every category off is not AllOff")
	}
	if off.ModeFor(CategoryAccount) != ModeImmediate {
		t.Error("account email must be sent whatever the person chose")
	}
	if DefaultPrefs("a@b.io").AllOff() {
		t.Error("defaults read as all off")
	}
}

func TestPrefsUpdate_Validate(t *testing.T) {
	tests := []struct {
		name    string
		modes   map[string]string
		wantErr string
	}{
		{"every category", AllCategories(ModeDaily).Categories, ""},
		{"account", map[string]string{CategoryAccount: ModeOff}, "always sent"},
		{"unknown category", map[string]string{"carrier-pigeon": ModeOff}, "unknown category"},
		{"unknown mode", map[string]string{CategoryShare: "weekly"}, "must be off, immediate or daily"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := PrefsUpdate{Categories: tc.modes}.Validate()
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("unexpected error %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Errorf("error %v, want one saying %q", err, tc.wantErr)
			}
		})
	}
}

func TestCategoryLabel(t *testing.T) {
	for _, c := range append(append([]string{}, EmailCategories...), CategoryAccount) {
		if CategoryLabel(c) == c {
			t.Errorf("%s has no label", c)
		}
	}
	if CategoryLabel(CategoryComment) != "Feedback" || CategoryLabel(CategoryScriptRun) != "Automations" {
		t.Error("the settings page's names changed")
	}
	if CategoryLabel("other") != "other" {
		t.Error("an unknown category is not returned as itself")
	}
}

func TestValidMode(t *testing.T) {
	for _, m := range []string{ModeOff, ModeImmediate, ModeDaily} {
		if !ValidMode(m) {
			t.Errorf("ValidMode(%q) = false", m)
		}
	}
	for _, m := range []string{"", "weekly", "IMMEDIATE"} {
		if ValidMode(m) {
			t.Errorf("ValidMode(%q) = true", m)
		}
	}
}
