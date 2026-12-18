package sitetool

import (
	"encoding/json"
	"fmt"
	"maps"

	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// publishAnswer is a publish as manage_site answers it (#3172): the release
// with how many redirect and header rules it has and which changed, and every
// rule only when verbose asks for them. A site moved from another host has
// hundreds of redirects, and a change to one template changes none.
func publishAnswer(pub *sitesvc.Published, verbose bool) (map[string]any, error) {
	out, err := fieldsOf(pub)
	if err != nil {
		return nil, err
	}
	rules, err := fieldsOf(pub.Rules)
	if err != nil {
		return nil, err
	}
	maps.Copy(out, rules)
	if rel, ok := out[fieldRelease].(map[string]any); ok && !verbose {
		delete(rel, "redirects")
		delete(rel, "headers")
	}
	return out, nil
}

// fieldsOf is v as its JSON object.
func fieldsOf(v any) (map[string]any, error) {
	out := map[string]any{}
	raw, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		return nil, fmt.Errorf("writing the publish answer: %w", err)
	}
	return out, nil
}
