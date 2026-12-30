package db_test

import (
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/utils/tests"

	"github.com/naufalraism/aemeath/db"
)

// noMigrator is a driver that cannot migrate, as one for a database that is
// only read may be: its Migrator is nil.
type noMigrator struct{ tests.DummyDialector }

func (noMigrator) Migrator(*gorm.DB) gorm.Migrator { return nil }

// Without models nothing is asked of the migrator.
func TestADriverThatCannotMigrate(t *testing.T) {
	if _, err := db.New(noMigrator{}); err != nil {
		t.Errorf("without models: %v", err)
	}
}
