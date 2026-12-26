//go:build goexperiment.jsonv2

package aemeath

import (
	"bytes"
	"encoding/json"
	jsonv2 "encoding/json/v2"
)

// nilIsNull reports whether a nil slice or map is null in a response. It is
// [] or {}: the generated types then need no "| null", and a frontend that
// loops over a list does not crash when it is empty.
const nilIsNull = false

// jsonOut is what encoding/json does, except for nil slices and maps.
var jsonOut = jsonv2.JoinOptions(json.DefaultOptionsV1(), jsonv2.FormatNilSliceAsNull(false), jsonv2.FormatNilMapAsNull(false))

// encodeJSON writes v as the JSON of a response, without a line break.
func encodeJSON(buf *bytes.Buffer, v any) error { return jsonv2.MarshalWrite(buf, v, jsonOut) }
