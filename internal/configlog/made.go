package configlog

import "net/http"

// VersionHeader carries the version a change made, on answers without a body
// too.
const VersionHeader = "X-Change-Version"

// SetHeader puts the version on an answer, if there is one.
func SetHeader(w http.ResponseWriter, version string) {
	if version != "" {
		w.Header().Set(VersionHeader, version)
	}
}
