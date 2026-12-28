package errheaders_test

import (
	"net/http"
	"testing"

	"github.com/naufalraism/aemeath/internal/errheaders"
)

func TestDrop(t *testing.T) {
	for _, c := range []struct {
		status    int
		cache     string
		wantETag  string
		wantCache string
	}{
		{304, "public", "v", "public"},
		{399, "public", "v", "public"},
		{400, "public", "", "public"},
		{404, "public", "", "public"},
		{499, "public", "", "public"},
		{500, "public", "", ""},
		{503, "private, No-Store", "", "private, No-Store"},
	} {
		h := http.Header{"Etag": {"v"}, "Cache-Control": {c.cache}, "X-Own": {"x"}}
		errheaders.Drop(h, c.status)
		if h.Get("ETag") != c.wantETag || h.Get("Cache-Control") != c.wantCache || h.Get("X-Own") != "x" {
			t.Errorf("%d: %v", c.status, h)
		}
	}
}
