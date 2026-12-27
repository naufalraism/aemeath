package mailer_test

import (
	"testing"
	"time"

	"github.com/naufalraism/aemeath/mailer"
)

// A server that takes the message and closes the connection without waiting
// for QUIT: Send reported a failure, and a job that retries sent the email
// three times.
func TestTakenMessageIsSent(t *testing.T) {
	f, cfg := startFake(t, fakeOpts{hangUp: true})
	if err := mailer.New(cfg).Send("ann@example.com", "Hi", "<p>Hi</p>"); err != nil {
		t.Errorf("Send: %v, but the server took the message", err)
	}
	if n, _, _, _ := f.state(); n != 1 {
		t.Errorf("%d messages delivered, want 1", n)
	}
}

// A server that takes the message and then does not answer QUIT held the
// caller, a request or a job's worker, until the timeout of 30 seconds.
func TestSendDoesNotWaitForTheGoodbye(t *testing.T) {
	f, cfg := startFake(t, fakeOpts{mute: true})
	cfg.Timeout = 20 * time.Second
	start := time.Now()
	if err := mailer.New(cfg).Send("ann@example.com", "Hi", "<p>Hi</p>"); err != nil {
		t.Errorf("Send: %v, but the server took the message", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Send took %v", d)
	}
	if n, _, _, _ := f.state(); n != 1 {
		t.Errorf("%d messages delivered, want 1", n)
	}
}
