package aemeath_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/naufalraism/aemeath"
)

type letterIn struct {
	Subject string `form:"subject" json:"subject"`
	Note    string `json:"note"`
	Sender  found  `json:"sender"`
	Scratch int
}

type letterNeedsNote struct {
	Subject string `form:"subject"`
	Note    string `json:"note" validate:"required"`
}

// A request has one body. With form and json fields in one input, client.ts
// offered both and sent the form, so the JSON fields were lost without a
// word, and a required one refused every request.
func TestAnInputWithAFormHasNoJSONBody(t *testing.T) {
	var log bytes.Buffer
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(&log, nil)))
	aemeath.POST(app, "/letters", func(_ *aemeath.Ctx, in letterIn) (string, error) { return in.Subject, nil })
	contains(t, "the log", log.String(), "letterIn.Note has a json tag but the input is read from a form", "letterIn.Sender")
	if strings.Contains(log.String(), "Subject") || strings.Contains(log.String(), "Scratch") {
		t.Errorf("a warning about a field that is fine:\n%s", log.String())
	}
	contains(t, "client.ts", app.TypeScriptClient(), "postLetters: (input?: { form?: { subject?: string | undefined } }) =>")
	if zod := app.ZodSchemas(); strings.Contains(zod, "postLettersBodySchema") || strings.Contains(zod, "FoundSchema") {
		t.Errorf("schemas.ts describes the JSON fields:\n%s", zod)
	}

	msg := panicText(func() {
		aemeath.POST(app, "/bad", func(*aemeath.Ctx, letterNeedsNote) (string, error) { return "", nil })
	})
	contains(t, "the panic", msg, "letterNeedsNote.Note is required but never filled")
}
