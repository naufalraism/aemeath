package mysql_test

import (
	"strings"
	"testing"

	gormmysql "gorm.io/driver/mysql"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db/mysql"
)

// Without parseTime a time.Time column cannot be read. No server is asked
// while only the TypeScript is written, so this runs everywhere.
func TestTimesAreRead(t *testing.T) {
	t.Setenv(aemeath.EnvTypeScriptOut, t.TempDir())
	p, err := mysql.Open("u:p@tcp(127.0.0.1:1)/app")
	if err != nil {
		t.Fatal(err)
	}
	if d := p.DB.Dialector.(*gormmysql.Dialector); !strings.Contains(d.DSN, "parseTime=true") {
		t.Errorf("%s", d.DSN)
	}
}
