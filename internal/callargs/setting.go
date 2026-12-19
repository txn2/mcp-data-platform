package callargs

// ConfigKey is the API connection setting that keeps, or does not keep, what
// callers send: on unless it is false.
const ConfigKey = "keep_call_arguments"

// Keeps reads the setting from a connection's configuration: on when it is
// absent, and off for a value that is neither true nor false, since a setting
// that cannot be read keeps nothing.
func Keeps(config map[string]any) bool {
	switch v := config[ConfigKey].(type) {
	case nil:
		return true
	case bool:
		return v
	case string:
		return v == "true"
	}
	return false
}

// Carry keeps the setting off across a save that does not name it: a
// configuration written by somebody who did not know of it must not start
// keeping what callers send. Turning it on is saying true.
func Carry(stored, saved map[string]any) {
	if _, named := saved[ConfigKey]; !named && !Keeps(stored) {
		saved[ConfigKey] = false
	}
}
