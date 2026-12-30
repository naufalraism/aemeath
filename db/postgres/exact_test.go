package postgres_test

import (
	"testing"

	"github.com/naufalraism/aemeath"
	"github.com/naufalraism/aemeath/db/postgres"
)

// A key/value string is no URL: a % in its password is a %.
func TestAPasswordWithAPercentSign(t *testing.T) {
	t.Setenv(aemeath.EnvTypeScriptOut, t.TempDir()) // no server is asked
	p, err := postgres.Open("host=127.0.0.1 port=1 user=u password=a%zz dbname=app")
	if err != nil {
		t.Fatal(err)
	}
	_ = p.Close()
}
