package aemeath

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// words is a list in Go and one text on the wire.
type words []string

func (w *words) UnmarshalText(b []byte) error { *w = strings.Fields(string(b)); return nil }

type bindForms struct {
	Words  words    `form:"words"`
	WordsP *words   `form:"words_p"`
	Tags   []string `form:"tags"`
	Off    string   `form:"-"`
	Page   int      `query:"page"`
	Home   struct { // left out, so what it needs does not matter
		Street string `json:"street" validate:"required"`
	} `json:"-"`
}

func TestReadingAnInput(t *testing.T) {
	app, log := loggedApp()
	POST(app, "/form", func(_ *Ctx, in bindForms) ([]any, error) {
		return []any{in.Words, in.WordsP, in.Tags, in.Off}, nil
	})
	POST(app, "/json", func(_ *Ctx, in struct {
		Words words    `query:"words"`
		Tags  []string `query:"tags"`
		Name  string   `json:"name"`
	},
	) ([]any, error) {
		return []any{in.Words, in.Tags == nil, in.Name}, nil
	})
	GET(app, "/plain", func(_ *Ctx, _ struct{ Untagged string }) (int, error) { return 0, nil })
	POST(app, "/list", func(_ *Ctx, in []int) (int, error) { return len(in), nil })
	POST(app, "/files", func(_ *Ctx, in struct {
		F *multipart.FileHeader `form:"f"`
	},
	) (int, error) {
		return 0, nil
	})
	if log.Len() > 0 {
		t.Errorf("a warning about nothing: %s", log)
	}

	const form, js = "application/x-www-form-urlencoded", "application/json"
	for _, c := range []struct {
		path, ct, body string
		code           int
		want           string
	}{
		{"/form", form, "words=a+b&words_p=c+d&tags=x&tags=y&-=no&Off=no", 200, `[["a","b"],["c","d"],["x","y"],""]`},
		{"/form?page=x", form, "words=a", 400, "query parameter 'page'"},
		{"/form", form, "", 200, `[[],null,[],""]`},
		{"/json?words=a+b", js, `{"name":"n"}`, 200, `[["a","b"],true,"n"]`},
		{"/json?tags=a", js, `{}`, 200, `[[],false,""]`},
		{"/json", js + "; charset", `{}`, 415, "application/json"},
		{"/list", js, "[1,2]", 200, "2"},
		{"/files", form, "a=b", 415, `Content-Type must be multipart/form-data"`},
		{"/files", "text/plain", "a=b", 415, `Content-Type must be multipart/form-data"`},
		{"/form", "text/plain", "a=b", 415, `multipart/form-data or application/x-www-form-urlencoded"`},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
		r.Header.Set("Content-Type", c.ct)
		if app.ServeHTTP(w, r); w.Code != c.code || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s %s: %d %s, want %d %s", c.path, c.body, w.Code, w.Body, c.code, c.want)
		}
	}
	for _, path := range []string{"/form", "/json", "/list"} { // as http.NewRequest without a body leaves it
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", path, nil)
		r.Body = nil
		if app.ServeHTTP(w, r); w.Code != 200 {
			t.Errorf("%s without a body: %d %s", path, w.Code, w.Body)
		}
	}
}

func TestWildcards(t *testing.T) {
	got := wildcards("/a/{x}/b/{y}/{rest...}")
	if len(got) != 3 || !got["x"] || !got["y"] || !got["rest"] {
		t.Errorf("%v", got)
	}
	if got := wildcards("/a/{x"); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

func TestTheNumberOfErrorsIsLimited(t *testing.T) {
	errs := make([]FieldError, 3)
	for limit, want := range map[int]int{0: 3, 1: 1, 2: 2, 3: 3, 4: 3} {
		if got := len(capErrors(errs, limit)); got != want {
			t.Errorf("limit %d: %d errors", limit, got)
		}
	}
}

func TestAMethodIsWrittenInCapitals(t *testing.T) {
	for _, method := range []string{"get", "", "GE T"} {
		func() {
			defer func() {
				if r, _ := recover().(string); !strings.Contains(r, "is not an HTTP method") {
					t.Errorf("%q: %v", method, r)
				}
			}()
			Route(New(), method, "/", func(*Ctx, struct{}) (int, error) { return 0, nil })
		}()
	}
}

// upload is a form with one file of n bytes, read with nothing kept in memory.
func upload(t *testing.T, content []byte) *multipart.FileHeader {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	w, err := mw.CreateFormFile("f", "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(content)
	_ = mw.Close()
	form, err := multipart.NewReader(&b, mw.Boundary()).ReadForm(-10 << 20) // the reader adds 10 MB of its own
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = form.RemoveAll() })
	return form.File["f"][0]
}

func TestTheTypeOfAnUpload(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	field := func(tag string) (errs func(*multipart.FileHeader) int) {
		f := reflect.StructField{Name: "F", Type: fileHeaderPtrType, Tag: reflect.StructTag(tag)}
		return func(fh *multipart.FileHeader) int { return len(checkFiles("f", f, []*multipart.FileHeader{fh})) }
	}
	text := field(`form:"f" accept:"text/plain"`)
	for _, n := range []int{0, 1, 511, 512, 513, 5000} {
		if text(upload(t, bytes.Repeat([]byte("a"), n))) != 0 {
			t.Errorf("a text of %d bytes is refused", n)
		}
	}
	none := field(`form:"f" maxsize:"0"`)
	if none(upload(t, nil)) != 0 || none(upload(t, []byte("a"))) != 1 {
		t.Error("maxsize 0 is for empty files")
	}
	if acceptsType([]string{"text/pla", "text/*x"}, "text/plain") || !acceptsType([]string{"text/*"}, "text/plain") || !acceptsType([]string{"*/*"}, "text/plain") {
		t.Error("a type is accepted by its name or by text/*")
	}

	// The file on the disk is gone, or cannot be read: not accepted unseen.
	fh := upload(t, []byte("abc"))
	files, _ := filepath.Glob(filepath.Join(tmp, "multipart-*"))
	if len(files) == 0 {
		t.Fatal("nothing on the disk")
	}
	open := func() int {
		fds, _ := os.ReadDir("/proc/self/fd")
		return len(fds)
	}
	before := open()
	for range 20 {
		_ = text(fh)
	}
	if runtime.GOOS == "linux" && open() > before+5 {
		t.Errorf("%d open files, %d before", open(), before)
	}
	for _, f := range files {
		_ = os.Remove(f)
	}
	if mt, err := sniff(fh); err == nil || text(fh) != 1 || field(`form:"f" accept:"*/*"`)(fh) != 1 {
		t.Errorf("a file that is gone: %q %v", mt, err)
	}
	if runtime.GOOS != "windows" {
		for _, f := range files {
			_ = os.Mkdir(f, 0o700)
		}
		if mt, err := sniff(fh); err == nil {
			t.Errorf("a folder in its place: %q", mt)
		}
	}
}

// The files of a refused form do not stay on the disk, also when a middleware
// put a copy of the request in the Ctx.
func TestARefusedFormLeavesNoFiles(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	app, _ := loggedApp()
	app.SetMaxMultipartBytes(64 << 20)
	app.Use(func(next HandlerFunc) HandlerFunc {
		return func(c *Ctx) error {
			if c.R.Header.Get("X-Copy") != "" {
				c.R = c.R.WithContext(c.R.Context())
			}
			return next(c)
		}
	})
	seen := 0
	POST(app, "/", func(_ *Ctx, _ struct {
		F *multipart.FileHeader `form:"f"`
		N int                   `form:"n"`
	},
	) (int, error) {
		left, _ := os.ReadDir(tmp)
		seen = len(left)
		return 0, nil
	})
	for i, n := range []string{"1", "x", "1", "x"} {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		w, _ := mw.CreateFormFile("f", "a")
		_, _ = io.CopyN(w, zeroReader{}, 45<<20)
		_ = mw.WriteField("n", n)
		_ = mw.Close()
		r := httptest.NewRequest("POST", "/", &b)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		if i > 1 {
			r.Header.Set("X-Copy", "1")
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		if left, _ := os.ReadDir(tmp); len(left) != 0 || (rec.Code == http.StatusOK) != (n == "1") {
			t.Errorf("n=%s: %d, %d files left", n, rec.Code, len(left))
		}
	}
	if seen == 0 {
		t.Error("the upload never was on the disk, so this proves nothing")
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }
