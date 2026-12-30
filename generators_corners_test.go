package aemeath_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/naufalraism/aemeath"
)

// The corners testdata/everything does not have: every kind of field that is
// written in one direction only, bounds beyond the type, names in use.

type cornerLevel int

func (l cornerLevel) MarshalText() ([]byte, error)  { return []byte("level"), nil }
func (l *cornerLevel) UnmarshalText(b []byte) error { return nil }

type cornerWord string

func (w cornerWord) MarshalText() ([]byte, error)  { return []byte(w), nil }
func (w *cornerWord) UnmarshalText(b []byte) error { *w = cornerWord(b); return nil }

type cornerRaw string

func (r cornerRaw) MarshalJSON() ([]byte, error)  { return json.Marshal(string(r)) }
func (r *cornerRaw) UnmarshalJSON(b []byte) error { return nil }

// Numbers beyond 2^53 that do not travel as numbers.
type (
	cornerTextID int64
	cornerJSONID int64
)

func (i cornerTextID) MarshalText() ([]byte, error)  { return []byte("id"), nil }
func (i *cornerTextID) UnmarshalText(b []byte) error { return nil }
func (i cornerJSONID) MarshalJSON() ([]byte, error)  { return []byte("[1]"), nil }
func (i *cornerJSONID) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &[]int{}) }

type cornerIntP *int

type 名前 struct{ 名 string } //nolint:unused // the generators must leave the field out

type cornerHidden struct{ Never string }

type cornerGetOnly struct{ Never string }

// Read from the query in one route and sent as JSON by another.
type cornerBoth struct {
	At    time.Time `json:"at" query:"at"`
	Codes []int     `json:"codes" query:"codes" validate:"max=3"`
	Big   int64     `json:"big,string" query:"big"`
	Must  *int64    `json:"must,string" query:"must" validate:"required"`
}

// The names of these are taken by the framework's own schemas and types.
type (
	Error           struct{ Why string }
	FieldError      struct{ Which string }
	ValidationError struct{ What string }
	ApiError        struct{ How string }
	Client          struct{ Who string }
)

type cornerAddress struct {
	City string `json:"city" validate:"required"`
	Note string `json:"-"`
}

type cornerFree struct {
	Zip string       `json:"zip" validate:"max=5"`
	Hid cornerHidden `json:"-"`
}

type cornerOnlyIn struct {
	Secret cornerDeepIn `json:"-"`
	Kept   cornerFree   `json:"kept"`
}

type cornerDeepIn struct{ Lost string }

type cornerNode struct {
	Next *cornerNode           `json:"next"`
	All  map[string]cornerNode `json:"all"`
}

type cornerRules struct {
	I8Wide   int8                    `json:"i8_wide" validate:"min=-500,max=500"`
	I8Edge   int8                    `json:"i8_edge" validate:"gt=-128,lt=127"`
	I8Open   int8                    `json:"i8_open" validate:"gt=-500,lt=500"`
	U8Low    uint8                   `json:"u8_low" validate:"gt=-1,lt=256"`
	U8Both   uint8                   `json:"u8_both" validate:"gte=3,gt=3,lt=9,lte=9"`
	U16Same  uint16                  `json:"u16_same" validate:"min=0,max=65535"`
	I64Big   int64                   `json:"i64_big" validate:"gte=9007199254740993,max=9223372036854775807"`
	F64Big   float64                 `json:"f64_big" validate:"max=1e21"`
	F64Most  float64                 `json:"f64_most" validate:"max=1e22,gt=-1e20"`
	F32Open  float32                 `json:"f32_open" validate:"gt=0,lt=1"`
	Req0     string                  `json:"req0" validate:"required,min=0"`
	Req3     string                  `json:"req3" validate:"required,min=3"`
	ReqLen   string                  `json:"req_len" validate:"required,len=3"`
	ReqMax   string                  `json:"req_max" validate:"required,max=3"`
	ListReq0 []string                `json:"list_req0" validate:"required,min=0"`
	ListLen  []string                `json:"list_len" validate:"required,len=2"`
	MapReq   map[string]int          `json:"map_req" validate:"required"`
	Multi    string                  `json:"multi" validate:"pattern=(?m)^a$"`
	Fold     string                  `json:"fold" validate:"pattern=(?i)^\\bx$"`
	OneP     *string                 `json:"one_p" validate:"oneof=a b"`
	OneMax   string                  `json:"one_max" validate:"oneof=a bbbb,max=2"`
	OneFloat float64                 `json:"one_float" validate:"oneof=1.5 2"`
	LevelOne cornerLevel             `json:"level_one" validate:"oneof=1 2" example:"high"`
	LevelMin cornerLevel             `json:"level_min" validate:"min=1"`
	Word     cornerWord              `json:"word" validate:"oneof=x y" example:"x"`
	WordMin  cornerWord              `json:"word_min" validate:"required,min=2"`
	Raw      cornerRaw               `json:"raw" validate:"oneof=x y" example:"\"x\""`
	RawMsg   json.RawMessage         `json:"raw_msg" example:"{\"a\":1}"`
	Long     time.Duration           `json:"long" validate:"min=1" example:"5"`
	When     time.Time               `json:"when" example:"2026-12-30T08:00:00Z" description:"the day"`
	Quoted   int32                   `json:"quoted,string" validate:"min=5" example:"7"`
	QuotedP  *int64                  `json:"quoted_p,string"`
	QuotedR  *uint8                  `json:"quoted_r,string" validate:"required"`
	QuotedB  bool                    `json:"quoted_b,string" example:"true"`
	QuotedN  json.Number             `json:"quoted_n,string"`
	QuotedW  *string                 `json:"quoted_w,omitempty"`
	Wide     uint64                  `json:"wide"`
	WideL    []int64                 `json:"wide_l"`
	QuotedL  []int                   `json:"quoted_l,string"` //nolint:staticcheck // json v1 ignores it here, v2 does not
	QuotedI  cornerIntP              `json:"quoted_i,string"`
	TextID   cornerTextID            `json:"text_id"`
	JSONID   cornerJSONID            `json:"json_id" example:"[1]"`
	Tighter  int                     `json:"tighter" validate:"min=1,gte=5,max=9,lte=7"`
	Exact    int64                   `json:"exact" validate:"gte=9007199254740992,min=9007199254740993"`
	BytesReq []byte                  `json:"bytes_req" validate:"required"`
	BytesMin []byte                  `json:"bytes_min" validate:"required,min=2"`
	RawP     []*cornerRaw            `json:"raw_p"`
	Kanji    名前                      `json:"kanji"`
	Address  cornerAddress           `json:"address" description:"where it goes"`
	AddressP *cornerAddress          `json:"address_p" description:"or not"`
	Free     cornerFree              `json:"free"`
	FreeL    []*cornerFree           `json:"free_l" validate:"min=1"`
	AnyL     []any                   `json:"any_l"`
	AnyM     map[string]any          `json:"any_m"`
	ArrReq   [2]cornerAddress        `json:"arr_req"`
	Deep     [][][][][][][][][][]int `json:"deep"`
	Bytes    [][]byte                `json:"bytes"`
	Inline   struct {
		In    cornerInline `json:"in"`
		Out   cornerDeepIn `json:"-"`
		Param string       `json:"param" query:"p"`
	} `json:"inline"`
	Params struct {
		Q string `query:"q"`
		H string `header:"h" json:"h"`
	} `json:"params"`
}

type cornerInline struct{ V int }

type cornerForm struct {
	Title string                  `form:"title"`
	Kind  string                  `form:"kind" validate:"oneof=a b"`
	Need  []string                `form:"need" validate:"required,max=3"`
	File  *multipart.FileHeader   `form:"file" validate:"required"`
	Maybe *multipart.FileHeader   `form:"maybe"`
	Files []*multipart.FileHeader `form:"files" validate:"max=2"`
	Num   int64                   `form:"num" json:"num,string"`
	Q     string                  `query:"q"`
	H     string                  `header:"X-H" validate:"required"`
}

type cornerHead struct {
	Name string        `json:"name"` // never bound: a GET has no body
	Free cornerGetOnly `json:"free"`
	Q    []int         `query:"q" validate:"required"`
	S    string        `query:"s" validate:"min=2"`
}

func corners(log io.Writer) *aemeath.App {
	app := aemeath.New()
	app.SetLogger(slog.New(slog.NewTextHandler(log, nil)))
	aemeath.POST(app, "/rules", func(_ *aemeath.Ctx, in cornerRules) (cornerRules, error) { return in, nil })
	aemeath.POST(app, "/names", func(*aemeath.Ctx, struct {
		E Error
		F FieldError
		V ValidationError
		A ApiError
		C Client
	}) (struct {
		E Error
		F FieldError
		V ValidationError
		A ApiError
		C Client
	}, error) {
		panic("not called")
	})
	aemeath.POST(app, "/only-in", func(*aemeath.Ctx, cornerOnlyIn) (aemeath.Handled, error) { return aemeath.Handled{}, nil })
	aemeath.GET(app, "/node", func(*aemeath.Ctx, struct{}) (cornerNode, error) { return cornerNode{}, nil })
	aemeath.GET(app, "/head", func(*aemeath.Ctx, cornerHead) ([]any, error) { return nil, nil })
	aemeath.Route(app, "HEAD", "/head", func(*aemeath.Ctx, struct {
		Q string `query:"q"`
	}) (aemeath.Handled, error) {
		return aemeath.Handled{}, nil
	})
	aemeath.POST(app, "/form/{id}", func(*aemeath.Ctx, cornerForm) (map[string]any, error) { return nil, nil })
	aemeath.DELETE(app, "/a/{id}/b/{id2}", func(*aemeath.Ctx, struct {
		ID2 int `path:"id2" validate:"min=1"`
	}) (any, error) {
		return nil, nil
	})
	aemeath.GET(app, "/list_x", func(*aemeath.Ctx, struct {
		H string `header:"X-H" validate:"required"`
	}) ([]*cornerFree, error) {
		return nil, nil
	})
	aemeath.GET(app, "/list-x", func(*aemeath.Ctx, struct {
		H string `header:"X-H"`
	}) (map[string]*cornerFree, error) {
		return nil, nil
	})
	aemeath.GET(app, "/op", func(*aemeath.Ctx, struct{}) (int, error) { return 0, nil }, aemeath.OperationID("日本"))
	aemeath.GET(app, "/op2", func(*aemeath.Ctx, struct{}) (int, error) { return 0, nil }, aemeath.OperationID("9_é-~x"))
	aemeath.PUT(app, "/map", func(_ *aemeath.Ctx, in map[string]cornerAddress) (map[string]cornerAddress, error) { return in, nil })
	aemeath.GET(app, "/both", func(_ *aemeath.Ctx, in cornerBoth) (cornerBoth, error) { return in, nil })
	aemeath.GET(app, "/no-body", func(*aemeath.Ctx, []cornerGetOnly) (int, error) { return 0, nil })
	aemeath.GET(app, "/raw", func(*aemeath.Ctx, struct{}) (*cornerRaw, error) { return nil, nil })
	aemeath.POST(app, "/form-optional", func(*aemeath.Ctx, struct {
		H string `header:"X-H" validate:"required"`
		T string `form:"t"`
	}) (bool, error) {
		return true, nil
	})
	return app
}

func TestGeneratorsWriteTheCorners(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("the files have what an int holds in 64 bits")
	}
	compareGenerated(t, corners(io.Discard), "testdata/corners/")
}

// A function that cannot have its name is told about, and only that.
func TestNamesTakenTwiceAreLogged(t *testing.T) {
	var log bytes.Buffer
	app := corners(&log)
	log.Reset()
	_ = app.TypeScriptClient()
	if s := log.String(); strings.Count(s, "\n") != 1 || !strings.Contains(s, "already taken") || !strings.Contains(s, "using=getListX2") {
		t.Errorf("%s", s)
	}
}
