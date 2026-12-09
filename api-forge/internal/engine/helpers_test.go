package engine

import (
	"encoding/json"
	"flag"
)

// updateGoldens is set with -update to regenerate the golden files.
var updateGoldens = flag.Bool("update", false, "regenerate golden files")

// jsonUnmarshalImpl / jsonMarshalIndentImpl are split into helpers so the
// tests don't import encoding/json directly (smaller diffs).
func jsonUnmarshalImpl(raw []byte, v interface{}) error {
	return json.Unmarshal(raw, v)
}

func jsonMarshalIndentImpl(v interface{}) ([]byte, error) {
	return json.MarshalIndent(v, "", "  ")
}
