package codeversions

import "go.starlark.net/syntax"

// loadStatement is one load of a script.
type loadStatement struct {
	module string
	// raw is the module as it is written, with its quotes.
	raw              string
	line, moduleLine int
	functions        []string
}

func loadStatements(file *syntax.File) []loadStatement {
	var out []loadStatement
	for _, stmt := range file.Stmts {
		s, ok := stmt.(*syntax.LoadStmt)
		if !ok {
			continue
		}
		module, _ := s.Module.Value.(string)
		one := loadStatement{module: module, raw: s.Module.Raw, line: int(s.Load.Line), moduleLine: int(s.Module.TokenPos.Line)}
		// From holds the names in the library, To the ones they get here.
		for _, name := range s.From {
			one.functions = append(one.functions, name.Name)
		}
		out = append(out, one)
	}
	return out
}
