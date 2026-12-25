package handlerfacts

import (
	"go.starlark.net/syntax"
)

// What AsksApproval answers.
const (
	AsksYes = "yes"
	AsksNo  = "no"
	// AsksLibrary is code that does not ask itself and loads a library that
	// may.
	AsksLibrary = "library"
)

// AsksApproval says whether code waits until somebody approves a file
// (platform.require_approved), which is when the approvers of a data event are
// asked (#3413).
func AsksApproval(source string) string {
	file, err := (&syntax.FileOptions{}).Parse("main.star", source, 0)
	if err != nil {
		return AsksNo
	}
	answer := AsksNo
	syntax.Walk(file, func(n syntax.Node) bool {
		switch t := n.(type) {
		case *syntax.LoadStmt:
			if answer == AsksNo {
				answer = AsksLibrary
			}
		case *syntax.DotExpr:
			if t.Name.Name == "require_approved" {
				answer = AsksYes
			}
		}
		return answer != AsksYes
	})
	return answer
}
