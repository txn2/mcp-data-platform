package projecttool

import (
	"encoding/json"
	"slices"
	"strings"
)

// CmdHelp answers what a command takes, who may use it and an example, or the
// commands of an area.
const CmdHelp = "help"

const argAbout = "about"

// AreaHelp is an area with its commands.
type AreaHelp struct {
	Area     string        `json:"area"`
	About    string        `json:"about"`
	Commands []CommandLine `json:"commands"`
}

// CommandLine is a command in the list of an area.
type CommandLine struct {
	Command   string   `json:"command"`
	Does      string   `json:"does"`
	Who       string   `json:"who"`
	Arguments []string `json:"arguments"`
}

// CommandHelp is one command.
type CommandHelp struct {
	CommandLine
	Area      string          `json:"area"`
	Arguments []ArgumentHelp  `json:"arguments"`
	Example   json.RawMessage `json:"example"`
}

// ArgumentHelp is one argument of a command.
type ArgumentHelp struct {
	Name     string `json:"name"`
	Required bool   `json:"required,omitempty"`
	// Takes is its type, and OneOf the words it is one of.
	Takes string   `json:"takes"`
	OneOf []string `json:"one_of,omitempty"`
	About string   `json:"about"`
}

// help answers about a command or an area, or lists the areas.
func help(about string) (any, bool) {
	about = strings.ToLower(strings.TrimSpace(about))
	if about == "" {
		out := make([]AreaHelp, len(areas))
		for i, a := range areas {
			out[i] = a.help()
		}
		return map[string]any{"areas": out}, true
	}
	for _, a := range areas {
		if a.name == about {
			return a.help(), true
		}
		for _, c := range a.commands {
			if c.name == about {
				return c.help(a.name), true
			}
		}
	}
	return nil, false
}

func (a area) help() AreaHelp {
	out := AreaHelp{Area: a.name, About: a.says, Commands: make([]CommandLine, len(a.commands))}
	for i, c := range a.commands {
		out.Commands[i] = c.line()
	}
	return out
}

func (c command) line() CommandLine {
	out := CommandLine{Command: c.name, Does: c.does, Who: c.who, Arguments: []string{}}
	for _, n := range c.takes() {
		name := n.name
		if n.required {
			name += " (required)"
		}
		out.Arguments = append(out.Arguments, name)
	}
	return out
}

func (c command) help(area string) CommandHelp {
	out := CommandHelp{CommandLine: c.line(), Area: area, Arguments: []ArgumentHelp{}, Example: c.call()}
	for _, n := range c.takes() {
		i := slices.IndexFunc(arguments, func(a argument) bool { return a.name == n.name })
		if i < 0 {
			continue // a test holds the two lists to each other
		}
		a := arguments[i]
		h := ArgumentHelp{Name: a.name, Required: n.required, Takes: typeOf(a.form), About: strings.TrimSpace(a.says + " " + a.more)}
		h.OneOf, _ = a.form[kEnum].([]string)
		out.Arguments = append(out.Arguments, h)
	}
	return out
}

// call is the command's example as a caller sends it.
func (c command) call() json.RawMessage {
	rest := strings.TrimPrefix(c.example, "{")
	if rest != "}" {
		rest = ", " + rest
	}
	return json.RawMessage(`{"command": "` + c.name + `"` + rest)
}

// typeOf is an argument's type in words.
func typeOf(form map[string]any) string {
	switch t := form[kType].(type) {
	case string:
		return t
	case []string:
		return strings.Join(t, " or ")
	}
	return "any"
}

// areaNames is the areas and the word for all of them, for a refusal.
func areaNames() string {
	names := make([]string, len(areas))
	for i, a := range areas {
		names[i] = a.name
	}
	return strings.Join(names, ", ")
}
