package originalpath

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFiled(t *testing.T) {
	long := "a-folder-with-a-name-longer-than-31-characters"
	for rel, want := range map[string][2]string{
		"Team Photos/Lobby (front).PNG": {"team-photos/lobby-front.png", "Lobby-front.PNG"},
		"Team Photos/lobby.png":         {"team-photos/lobby.png", "lobby.png"},
		"LOGO.png":                      {"logo.png", "LOGO.png"},
		"Bilder/Café Crème.jpg":         {"bilder/café-crème.jpg", "Café-Crème.jpg"},
		"Bilder/Cafe\u0301.jpg":         {"bilder/cafe.jpg", "Cafe.jpg"},
		long + "/a.png":                 {long[:31] + "/a.png", "a.png"},
	} {
		at, name, ok := Filed(rel)
		assert.True(t, ok, rel)
		assert.Equal(t, want, [2]string{at, name}, rel)
	}
	for _, rel := range []string{
		"", "team-photos/lobby-front.png", "((/a.png", "../a.png", "Team\\Photos/a.png", "a\x00B.png", "a\nB.png",
		"\xff.png", "A/", "Run.EXE", "@@@", strings.Repeat("A", 1025),
	} {
		_, _, ok := Filed(rel)
		assert.False(t, ok, "%q", rel)
	}
}

// TestFind: a file answers at its address and at the path it was given, and at
// no other; a failed read is told, and a record of a content folder is no file.
func TestFind(t *testing.T) {
	type file struct{ given string }
	const address, original = "team-photos/lobby-front.png", "Team Photos/Lobby (front).PNG"
	errDown := errors.New("down")
	lobby := &file{given: "Lobby-front.PNG"}
	var asked []string
	at := func(a string) (*file, error) {
		asked = append(asked, a)
		switch a {
		case address, "posts/launch.json":
			return lobby, nil
		case "down/lobby.png":
			return nil, errDown
		}
		return nil, nil //nolint:nilnil // no such file
	}
	find := func(ask Ask) (*file, error) {
		asked = nil
		return Find(ask, at, func(f *file) string { return f.given })
	}
	for name, tt := range map[string]struct {
		ask   Ask
		want  *file
		asked []string
	}{
		"its address":            {Ask{Rel: address}, lobby, []string{address}},
		"the path it was given":  {Ask{Rel: original}, lobby, []string{original, address}},
		"another spelling":       {Ask{Rel: "Team Photos/LOBBY (front).png"}, nil, []string{"Team Photos/LOBBY (front).png", address}},
		"an encoded slash":       {Ask{Rel: original, Encoded: true}, nil, []string{original}},
		"no such file":           {Ask{Rel: "None.PNG"}, nil, []string{"None.PNG", "none.png"}},
		"a record":               {Ask{Rel: "posts/launch.json", Content: true}, nil, nil},
		"a record as given":      {Ask{Rel: "Posts/Lobby-front.JSON", Content: true}, nil, nil},
		"a file beside a record": {Ask{Rel: original, Content: true}, lobby, []string{original, address}},
	} {
		got, err := find(tt.ask)
		require.NoError(t, err, name)
		assert.Same(t, tt.want, got, name)
		assert.Equal(t, tt.asked, asked, name)
	}
	for _, rel := range []string{"down/lobby.png", "Down/Lobby.PNG"} {
		_, err := find(Ask{Rel: rel})
		require.ErrorIs(t, err, errDown, rel)
	}
}
