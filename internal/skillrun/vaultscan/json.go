package vaultscan

import (
	"encoding/json"
	"io"
)

// EmitJSON writes v as JSON with SetEscapeHTML(false) and 2-space indent.
func EmitJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
