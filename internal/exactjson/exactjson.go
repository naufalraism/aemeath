// Package exactjson decodes a JSON object into a map without changing its
// whole numbers.
//
// encoding/json reads every number of a map[string]any as a float64, which
// holds whole numbers only up to 2^53. Ids larger than that (Snowflake ids,
// random 64-bit ids, CockroachDB's unique_rowid) came back as another number,
// and two of them as the same one: one user was read as another.
package exactjson

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
)

// Object decodes a JSON object. Numbers are float64, as encoding/json reads
// them, except the whole numbers a float64 cannot hold: those are an int64,
// or a uint64 or json.Number when they do not fit.
func Object(raw []byte) (map[string]any, error) { return Read(bytes.NewReader(raw)) }

// Read is Object for a reader.
func Read(r io.Reader) (map[string]any, error) {
	d := json.NewDecoder(r)
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		return nil, err
	}
	if err := Numbers(m); err != nil {
		return nil, err
	}
	return m, nil
}

// Numbers replaces every json.Number in m, however deep, as Object does.
func Numbers(m map[string]any) error {
	for k, v := range m {
		n, err := number(v)
		if err != nil {
			return err
		}
		m[k] = n
	}
	return nil
}

const maxExact = 1 << 53 // every whole number up to here is a float64

func number(v any) (any, error) {
	switch v := v.(type) {
	case map[string]any:
		return v, Numbers(v)
	case []any:
		for i, e := range v {
			n, err := number(e)
			if err != nil {
				return nil, err
			}
			v[i] = n
		}
	case json.Number:
		s := v.String()
		if strings.ContainsAny(s, ".eE") {
			return v.Float64()
		}
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			if -maxExact <= i && i <= maxExact {
				return v.Float64() // also keeps -0
			}
			return i, nil
		}
		if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			return u, nil
		}
		return v, nil
	}
	return v, nil
}
