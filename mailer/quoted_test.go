package mailer

import (
	"testing"
	"time"
)

// An address in quotes can hold > and spaces. Without the quotes, SMTP read
// another recipient, and even parameters, out of it.
func TestAddressesThatNeedQuotesAreRefused(t *testing.T) {
	for addr, ok := range map[string]bool{
		`ann@company.example`:                      true,
		`Ann Lee <ann@company.example>`:            true,
		`"ann"@company.example`:                    true, // the quotes are not needed
		`o'brien+tag=1.x_y-z@company.example`:      true,
		`日本@company.example`:                       true,
		`"ann@evil.example> "@company.example`:     false,
		`"a> NOTIFY=SUCCESS <x"@company.example`:   false,
		`"ann@evil.example"@company.example`:       false,
		`"ann lee"@company.example`:                false,
		`"ann..lee"@company.example`:               false,
		`X <"ann@evil.example>x"@company.example>`: false,
	} {
		_, errTo := newMessage("app@company.example", addr, "s", "b", time.Now())
		_, errFrom := newMessage(addr, "app@company.example", "s", "b", time.Now())
		if (errTo == nil) != ok || (errFrom == nil) != ok {
			t.Errorf("%s: as recipient %v, as sender %v; want accepted %v", addr, errTo, errFrom, ok)
		}
	}
}
