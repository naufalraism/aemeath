// Package tsnames holds Go types whose names collide with names the
// generated TypeScript uses, for the generator tests.
package tsnames

// Record collides with TypeScript's Record<K, V>.
type Record struct {
	A string `json:"a"`
}

// Blob collides with the DOM Blob used for file uploads.
type Blob struct {
	B string `json:"b"`
}

// Promise collides with the Promise every client method returns.
type Promise struct {
	P string `json:"p"`
}

// RequestInput collides with the client's internal request type.
type RequestInput struct {
	R string `json:"r"`
}

// Array, Error, FormData and Output collide with globals and hook types.
type (
	Array struct {
		X int `json:"x"`
	}
	Error struct {
		X int `json:"x"`
	}
	FormData struct {
		X int `json:"x"`
	}
	Output struct {
		X int `json:"x"`
	}
)

// In uses them all.
type In struct {
	Blob Blob              `json:"blob"`
	P    Promise           `json:"p"`
	R    RequestInput      `json:"r"`
	A    Array             `json:"a"`
	E    Error             `json:"e"`
	F    FormData          `json:"f"`
	O    Output            `json:"o"`
	Tags map[string]string `json:"tags"`
}
