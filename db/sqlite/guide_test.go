package sqlite_test

import (
	"path/filepath"
	"testing"

	"github.com/naufalraism/aemeath/db"
	"github.com/naufalraism/aemeath/db/sqlite"
)

type owner struct {
	ID   uint
	Name string
}

type note struct {
	ID      uint
	OwnerID uint
	Owner   owner `gorm:"constraint:OnDelete:CASCADE"`
}

// What docs/guide/database.md says about foreign keys in SQLite: off unless
// asked for, and why they are not on by default.
func TestForeignKeysAsTheGuideSays(t *testing.T) {
	for _, c := range []struct {
		option     string
		refused    bool
		afterwards int64 // notes left when a column of the owners is dropped
	}{{"", false, 3}, {"?_pragma=foreign_keys(1)", true, 0}} {
		p, err := sqlite.Open(filepath.Join(t.TempDir(), "a.db")+c.option, db.WithModels(&owner{}, &note{}))
		if err != nil {
			t.Fatal(err)
		}
		if err := p.DB.Create(&owner{Name: "ann"}).Error; err != nil {
			t.Fatal(err)
		}
		for range 3 {
			if err := p.DB.Omit("Owner").Create(&note{OwnerID: 1}).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := p.DB.Omit("Owner").Create(&note{OwnerID: 99}).Error; (err != nil) != c.refused {
			t.Errorf("%q: a note of nobody: %v, want refused %v", c.option, err, c.refused)
		}
		if err := p.DB.Migrator().DropColumn(&owner{}, "Name"); err != nil {
			t.Fatal(err)
		}
		var left int64
		if err := p.DB.Model(&note{}).Where("owner_id = 1").Count(&left).Error; err != nil {
			t.Fatal(err)
		}
		if left != c.afterwards {
			t.Errorf("%q: %d notes left, the guide says %d", c.option, left, c.afterwards)
		}
		_ = p.Close()
	}
}

// And about conditions in text, and Save.
func TestTextConditionsAndSaveAsTheGuideSays(t *testing.T) {
	p, err := sqlite.Open(filepath.Join(t.TempDir(), "a.db"), db.WithModels(&owner{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if err := p.DB.Create(&[]owner{{Name: "ann"}, {Name: "admin"}}).Error; err != nil {
		t.Fatal(err)
	}
	const sent = "name='admin'"
	var o owner
	if err := p.DB.First(&o, sent).Error; err != nil || o.Name != "admin" {
		t.Errorf("First(&o, text): %+v, %v; the guide says it is taken as SQL", o, err)
	}
	if err := p.DB.First(&owner{}, "id = ?", sent).Error; err == nil {
		t.Error("the placeholder did not keep the text apart")
	}

	var gone owner
	p.DB.First(&gone, 1)
	p.DB.Delete(&owner{}, 1)
	if r := p.DB.Model(&owner{}).Where("id = ?", 1).Updates(owner{Name: "x"}); r.Error != nil || r.RowsAffected != 0 {
		t.Errorf("Updates of a deleted row: %d rows, %v", r.RowsAffected, r.Error)
	}
	if err := p.DB.First(&owner{}, 1).Error; err == nil {
		t.Error("Updates brought the row back")
	}
	p.DB.Save(&gone)
	if err := p.DB.First(&owner{}, 1).Error; err != nil {
		t.Errorf("Save did not bring the row back (%v): the guide's warning is out of date", err)
	}
}
