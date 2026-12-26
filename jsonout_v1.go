//go:build !goexperiment.jsonv2

package aemeath

import (
	"bytes"
	"encoding/json"
)

// nilIsNull: the classic encoding/json (GOEXPERIMENT=nojsonv2) has no option
// for nil slices and maps, so there they stay null, and the generated types
// say so.
const nilIsNull = true

// encodeJSON writes v as the JSON of a response, without a line break.
func encodeJSON(buf *bytes.Buffer, v any) error {
	if err := json.NewEncoder(buf).Encode(v); err != nil {
		return err
	}
	buf.Truncate(buf.Len() - 1)
	return nil
}
