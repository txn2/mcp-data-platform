package storedfile

import "encoding/json"

// MetaVersions is the _meta key a call names the versions of its files by, and
// is answered with the ones it sent: a map of reference to version number. A
// call that is made again, by a script's host after an upstream asked it to
// wait or by a plan being sent, carries what it was first answered, so every
// attempt sends the same bytes. A version named here is found as any other is:
// it opens nothing the caller could not.
const MetaVersions = "mcp-data-platform/file_versions"

// Versions reads the MetaVersions entry of a call's _meta, nil when it carries
// none.
func Versions(meta map[string]any) map[string]int {
	named, ok := meta[MetaVersions]
	if !ok {
		return nil
	}
	raw, err := json.Marshal(named)
	if err != nil {
		return nil
	}
	var out map[string]int
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}
