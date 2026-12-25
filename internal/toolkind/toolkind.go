// Package toolkind groups the tools as a person tells them apart (#3439, #3441).
package toolkind

import "slices"

// Kind is one group of tools as a person tells them apart.
type Kind struct {
	Value string
	Name  string
}

// memoryKind is a part of Knowledge for a person, and a toolkit of its own
// here.
const (
	memoryKind    = "memory"
	knowledgeKind = "knowledge"
	platformKind  = "platform"
)

// All are the groups in the order they are shown.
var All = []Kind{
	{"search", "Search"},
	{"trino", "Databases"},
	{"s3", "File storage"},
	{knowledgeKind, "Knowledge"},
	{"portal", "Assets and files"},
	{"api", "APIs"},
	{"graphql", "GraphQL"},
	{"postgres", "Databases of applications"},
	{platformKind, "Platform"},
	{"mcp", "Connected servers"},
}

// Of is the group of a toolkit's kind.
func Of(toolkit string) string {
	switch toolkit {
	case memoryKind:
		return knowledgeKind
	case "":
		return platformKind
	default:
		return toolkit
	}
}

// SQL is Of over the column of audit_logs.
const SQL = "CASE COALESCE(toolkit_kind, '') WHEN '" + memoryKind + "' THEN '" + knowledgeKind + "' WHEN '' THEN '" + platformKind + "' ELSE toolkit_kind END"

// Name is what a person reads for a group.
func Name(value string) string {
	if i := Order(value); i < len(All) {
		return All[i].Name
	}
	return value
}

// Order is where a group stands; one nothing here knows is last.
func Order(value string) int {
	i := slices.IndexFunc(All, func(k Kind) bool { return k.Value == value })
	if i < 0 {
		return len(All)
	}
	return i
}
