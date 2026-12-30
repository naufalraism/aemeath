package aemeath_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

type everyColor uint8

func (c everyColor) MarshalText() ([]byte, error) { return []byte{'c', '0' + byte(c)}, nil }
func (c *everyColor) UnmarshalText(b []byte) error {
	*c = everyColor(b[len(b)-1] - '0')
	return nil
}

type everyOwnJSON struct{ N int }

func (everyOwnJSON) MarshalJSON() ([]byte, error)  { return []byte("1"), nil }
func (*everyOwnJSON) UnmarshalJSON(b []byte) error { return nil }

type UUID [2]byte

func (UUID) MarshalText() ([]byte, error)  { return []byte("u"), nil }
func (*UUID) UnmarshalText(b []byte) error { return nil }

type everyBase struct {
	BaseID  int64 `json:"base_id" validate:"min=1"`
	Hidden  string
	ignored string //nolint:unused // the generators must leave it out
}

type EveryPtrBase struct {
	Extra string `json:"extra"`
}

type everyHidden struct {
	Trace string `header:"X-Trace"`
	Lost  string
}

type everyTree struct {
	Name string      `json:"name"`
	Kids []everyTree `json:"kids"`
	Up   *everyTree  `json:"up,omitempty"`
}

type everyGeneric[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

type everyBody struct {
	everyBase
	*EveryPtrBase
	everyHidden `json:"-"`
	ID          UUID                    `path:"id"`
	Page        int                     `query:"page" validate:"min=1,max=100" description:"which page"`
	Tags        []string                `query:"tag" validate:"max=3"`
	Colors      []everyColor            `query:"color"`
	Lang        string                  `header:"Accept-Language" validate:"required"`
	Sid         string                  `cookie:"sid"`
	S           string                  `json:"s" validate:"required,min=2,max=5" description:"a */ text" example:"abc"`
	SP          *string                 `json:"sp" validate:"len=3"`
	SPO         *string                 `json:"spo,omitempty"`
	Email       string                  `json:"email" validate:"email"`
	URL         string                  `json:"url" validate:"url"`
	UUID        string                  `json:"uuid" validate:"uuid"`
	Date        string                  `json:"date" validate:"date"`
	Pat         string                  `json:"pat" validate:"required,pattern=^[a-z]{1,3}\\d$"`
	PatI        string                  `json:"pat_i" validate:"pattern=(?i)^a/b$"`
	Enum        string                  `json:"enum" validate:"oneof=a b"`
	EnumR       string                  `json:"enum_r" validate:"required,oneof=a b"`
	EnumN       int                     `json:"enum_n" validate:"oneof=1 2" example:"2"`
	EnumP       *int                    `json:"enum_p" validate:"oneof=1 2"`
	I8          int8                    `json:"i8"`
	I16         int16                   `json:"i16"`
	I32         int32                   `json:"i32"`
	I64         int64                   `json:"i64" validate:"gt=0,lt=10"`
	U8          uint8                   `json:"u8"`
	U16         uint16                  `json:"u16"`
	U32         uint32                  `json:"u32" validate:"gte=5"`
	U64         uint64                  `json:"u64"`
	F32         float32                 `json:"f32" validate:"gt=0.5"`
	F64         float64                 `json:"f64" validate:"lte=1.5"`
	IS          int64                   `json:"is,string"`
	US          *uint32                 `json:"us,string"`
	FS          float64                 `json:"fs,string"`
	BS          bool                    `json:"bs,string"`
	B           bool                    `json:"b"`
	BP          *bool                   `json:"bp" validate:"required"`
	Bytes       []byte                  `json:"bytes" validate:"max=5"`
	BytesR      []byte                  `json:"bytes_r" validate:"required,min=1"`
	Arr         [2]int                  `json:"arr"`
	List        []string                `json:"list" validate:"required,max=3"`
	ListMin     []int                   `json:"list_min" validate:"min=1"`
	ListLen     []int                   `json:"list_len" validate:"len=2"`
	ListP       *[]int                  `json:"list_p"`
	Nested      []map[string][]*int     `json:"nested"`
	Map         map[string]int          `json:"map" validate:"required,max=4"`
	MapLen      map[string]int          `json:"map_len" validate:"len=2"`
	MapInt      map[int]string          `json:"map_int"`
	MapColor    map[everyColor]bool     `json:"map_color"`
	Any         any                     `json:"any"`
	Raw         json.RawMessage         `json:"raw"`
	Num         json.Number             `json:"num"`
	Own         everyOwnJSON            `json:"own"`
	OwnP        *everyOwnJSON           `json:"own_p,omitempty"`
	Color       everyColor              `json:"color"`
	ColorP      *everyColor             `json:"color_p"`
	Time        time.Time               `json:"time"`
	TimeP       *time.Time              `json:"time_p"`
	IP          net.IP                  `json:"ip"`
	Tree        everyTree               `json:"tree"`
	TreeP       *everyTree              `json:"tree_p" validate:"required"`
	Page2       everyGeneric[everyTree] `json:"page2"`
	Page3       everyGeneric[[]string]  `json:"page3"`
	Inline      struct{ A, B int }      `json:"inline"`
	InlineL     []struct{ C *string }   `json:"inline_l"`
	Empty       struct{}                `json:"empty"`
	Odd         string                  `json:"odd-name"`
	Nope        string                  `json:"-"`
	Dash        string                  `json:"-,"` //nolint:staticcheck // the name is "-"
	Zero        int                     `json:"zero,omitempty"`
	ZeroT       time.Time               `json:"zero_t,omitzero"`
}

type everyForm struct {
	Kind  string                  `path:"kind"`
	Title string                  `form:"title" validate:"required,max=10"`
	N     *int                    `form:"n"`
	Tags  []string                `form:"tags" validate:"min=1"`
	OK    bool                    `form:"ok"`
	File  *multipart.FileHeader   `form:"file" validate:"required" maxsize:"5MB" accept:"image/png,application/pdf" description:"the scan"`
	More  []*multipart.FileHeader `form:"more" maxsize:"1KB"`
}

type everyFields struct {
	A string   `form:"a"`
	B []int    `form:"b"`
	C *float64 `form:"c" validate:"min=0"`
}

func everything() *aemeath.App {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	body := func(*aemeath.Ctx, everyBody) (everyBody, error) { return everyBody{}, nil }
	aemeath.POST(app, "/things/{id}", body, aemeath.Summary("Make */ a thing"), aemeath.Tags("things"), aemeath.Status(201), aemeath.RequireAuth())
	aemeath.PUT(app, "/things/{id}", body, aemeath.Deprecated())
	aemeath.PATCH(app, "/things/{id}/tree", func(_ *aemeath.Ctx, in everyTree) (*everyTree, error) { return &in, nil })
	aemeath.GET(app, "/things", func(*aemeath.Ctx, struct {
		Q     string     `query:"q" validate:"required,min=1"`
		Since *time.Time `query:"since"`
		On    bool       `query:"on"`
	}) (everyGeneric[everyTree], error) {
		return everyGeneric[everyTree]{}, nil
	})
	aemeath.GET(app, "/things/{id}/{rest...}", func(*aemeath.Ctx, struct {
		ID   int    `path:"id"`
		Rest string `path:"rest"`
		Etag string `header:"If-None-Match"`
	}) (aemeath.Handled, error) {
		return aemeath.Handled{}, nil
	})
	aemeath.DELETE(app, "/things/{id}", func(*aemeath.Ctx, struct {
		ID string `path:"id"`
	}) (struct{}, error) {
		return struct{}{}, nil
	})
	aemeath.POST(app, "/forms/{kind}", func(*aemeath.Ctx, everyForm) (string, error) { return "", nil })
	aemeath.POST(app, "/fields", func(*aemeath.Ctx, everyFields) ([]string, error) { return nil, nil })
	aemeath.POST(app, "/list", func(_ *aemeath.Ctx, in []everyColor) (map[string]time.Time, error) { return nil, nil })
	aemeath.POST(app, "/things-", func(*aemeath.Ctx, struct{}) (int, error) { return 0, nil })
	aemeath.GET(app, "/{$}", func(*aemeath.Ctx, struct{}) (bool, error) { return true, nil })
	aemeath.GET(app, "/9lives", func(*aemeath.Ctx, struct{}) (*string, error) { return nil, nil })
	aemeath.GET(app, "/9-lives", func(*aemeath.Ctx, struct{}) (any, error) { return nil, nil })
	return app
}

// What the generators write for every kind of field, rule and route, against
// testdata/everything. UPDATE_EVERYTHING=1 writes it: read the difference.
func TestGeneratorsWriteEverything(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("the files have what an int holds in 64 bits")
	}
	compareGenerated(t, everything(), "testdata/everything/")
}

func compareGenerated(t *testing.T, app *aemeath.App, want string) {
	t.Helper()
	dir := t.TempDir()
	if err := app.WriteTypeScript(dir); err != nil {
		t.Fatal(err)
	}
	doc, err := json.MarshalIndent(app.OpenAPI(aemeath.Info{Title: "Everything", Version: "1"}), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{"openapi.json": string(doc) + "\n"}
	for _, f := range []string{"client.ts", "schemas.ts", "hooks.ts"} {
		b, err := os.ReadFile(dir + "/" + f)
		if err != nil {
			t.Fatal(err)
		}
		got[f] = string(b)
	}
	for f, text := range got {
		path := want + f
		if os.Getenv("UPDATE_EVERYTHING") != "" {
			_ = os.MkdirAll(want, 0o755)
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		g, w := strings.Split(text, "\n"), strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
		for i := range max(len(g), len(w)) {
			var a, b string
			if i < len(g) {
				a = g[i]
			}
			if i < len(w) {
				b = w[i]
			}
			if a != b {
				t.Errorf("%s:%d\nwrites %q\nwant   %q", path, i+1, a, b)
				break
			}
		}
	}
}
