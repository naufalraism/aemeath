package aemeath

import "testing"

type helloPlugin struct{}

func (*helloPlugin) Apply(*App) error { return nil }

type auditPlugin struct{}

func (*auditPlugin) Apply(*App) error { return nil }

// Two plugins without fields have the same address, so the second one, of
// another type, was refused as "already registered".
func TestPluginsWithoutFieldsAreNotTheSame(t *testing.T) {
	app := New()
	if err := app.RegisterPlugin(&helloPlugin{}); err != nil {
		t.Fatal(err)
	}
	if err := app.RegisterPlugin(&auditPlugin{}); err != nil {
		t.Errorf("a plugin of another type: %v", err)
	}
	if err := app.RegisterPlugin(&helloPlugin{}); err == nil {
		t.Error("the same plugin twice was accepted")
	}
}
