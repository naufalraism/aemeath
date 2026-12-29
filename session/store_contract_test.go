package session_test

import (
	"testing"
	"time"

	"github.com/naufalraism/aemeath/internal/storetest"
	"github.com/naufalraism/aemeath/session"
)

func TestMemoryStoreContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) storetest.Store {
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		m := session.NewMemoryStore().WithClock(func() time.Time { return now })
		return storetest.Store{Store: m, Advance: func(d time.Duration) { now = now.Add(d) }}
	})
}

func TestMemoryStoreConcurrentRequests(t *testing.T) {
	storetest.RunConcurrentRequests(t, func(*testing.T) session.Store { return session.NewMemoryStore() })
}

func TestMemoryStoreValueTypes(t *testing.T) {
	storetest.RunValueTypes(t, func(*testing.T) session.Store { return session.NewMemoryStore() })
}

func TestMemoryStoreEndedSessionStaysEnded(t *testing.T) {
	storetest.RunEndedSessionStaysEnded(t, func(*testing.T) session.Store { return session.NewMemoryStore() })
}

func TestMemoryStoreChangesStay(t *testing.T) {
	storetest.RunChangesStay(t, func(*testing.T) session.Store { return session.NewMemoryStore() })
}

func TestMemoryStoreRenewTakesNewestData(t *testing.T) {
	storetest.RunRenewTakesNewestData(t, func(*testing.T) session.Store { return session.NewMemoryStore() })
}
