package cmd

import "encoding/json"

// jsonMarshal is a tiny wrapper to centralize JSON output (so tests can hook
// in if needed).
func jsonMarshal(v any) ([]byte, error) {
	return json.MarshalIndent(v, "", "  ")
}
