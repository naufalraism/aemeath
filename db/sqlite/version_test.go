package sqlite_test

import (
	"fmt"
	"testing"

	"github.com/naufalraism/aemeath/db/sqlite"
)

// The driver brings its own SQLite. It was from March 2023 (3.41.2), because
// nothing updated a dependency of a dependency: CVE-2025-6965 (memory
// corruption through crafted SQL) is fixed in 3.50.2.
func TestSQLiteIsRecent(t *testing.T) {
	plugin, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = plugin.Close() }()
	var version string
	if err := plugin.DB.Raw("SELECT sqlite_version()").Scan(&version).Error; err != nil {
		t.Fatal(err)
	}
	var major, minor, patch int
	if _, err := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatalf("version %q: %v", version, err)
	}
	if major*1_000_000+minor*1_000+patch < 3_050_002 {
		t.Errorf("SQLite %s is older than 3.50.2: update github.com/glebarez/go-sqlite", version)
	}
}
