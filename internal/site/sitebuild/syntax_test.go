package sitebuild

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The source a publish parses when no entry reaches it (#3008).
func TestParseableIsTheSourceTheBuildCompilesFrom(t *testing.T) {
	cfg, err := Parse([]byte(`{"entries":["src/main.tsx","app.tsx"],"exclude":["**/*.stories.tsx"]}`))
	require.NoError(t, err)
	for name, want := range map[string]bool{
		"src/Unused.tsx":       true,
		"lib/util.ts":          true,
		"other/x.jsx":          true,
		"src/legacy.js":        true,
		"src/deep/mod.mjs":     true,
		"public/vendor.js":     false,
		"vendor.js":            false,
		"src/Card.stories.tsx": false,
		"package.json":         false,
		ControlFile:            false,
		"src/style.css":        false,
	} {
		assert.Equal(t, want, cfg.Parseable(name), name)
	}
}

func TestCheckSyntaxSaysWhereAFileDoesNotParse(t *testing.T) {
	assert.Nil(t, CheckSyntax("src/ok.tsx", []byte("export const A = () => <b>{1 as number}</b>;\n")))
	assert.Nil(t, CheckSyntax("src/ok.js", []byte("export const A = () => <b/>;\n")), "a .js file may hold JSX, as its compile reads it")
	assert.Nil(t, CheckSyntax("src/style.css", []byte("not { css")), "only scripts are parsed")
	assert.Nil(t, CheckSyntax("src/notes.txt", []byte("{")))

	msgs := CheckSyntax("src/bad.ts", []byte("const a = 1;\nconst = ;\n"))
	require.NotEmpty(t, msgs)
	assert.Equal(t, "src/bad.ts", msgs[0].File)
	assert.Equal(t, 2, msgs[0].Line)
	assert.NotEmpty(t, msgs[0].Text)
}
