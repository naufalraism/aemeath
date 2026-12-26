# Validation

Add a `validate` tag to any input field. Rules are separated by commas.

```go
type CreateUserIn struct {
	Name  string `json:"name"  validate:"required,min=3,max=50"`
	Email string `json:"email" validate:"required,email"`
	Role  string `json:"role"  validate:"oneof=admin user guest"`
	Age   *int   `json:"age"   validate:"required,gte=18,lt=120"`
}
```

| Rule | Applies to | Meaning |
| :--- | :--- | :--- |
| `required` | all | present and non-empty |
| `min=N`, `max=N` | string (characters), slice/map (items), number (value) | inclusive bounds |
| `len=N` | string, slice, map | exactly N |
| `gt`, `gte`, `lt`, `lte` | numbers | comparisons |
| `oneof=a b c` | string, number | one of the values |
| `email`, `url`, `uuid` | string | `email`: `local@domain.tld` (non-ASCII letters allowed; `a@b` is refused). `url`: absolute http/https. `uuid`: 8-4-4-4-12 hex, any version. The Zod schemas and OpenAPI use the same patterns as the server |
| `date` | string | A day that exists, as `YYYY-MM-DD`, what `<input type="date">` sends: `2026-02-30` and `2026-1-5` are refused, `2028-02-29` is fine. For a moment (day and time), use a `time.Time` field |
| `pattern=REGEX` | string | regular expression (RE2). It takes the rest of the tag, so write it last: `validate:"required,pattern=^\\d{1,3}$"` (or `^[0-9]{1,3}$`). A struct tag is a Go string, so **a backslash must be doubled**: with `\d` the tag cannot be read, and Aemeath refuses to start rather than run without the field's rules. The Zod schemas carry a translation that matches the same strings in JavaScript; `(?m)` and the few other constructs without one are checked by the server only |

## The response

Every failure is reported at once, with status `422`, up to 100 per request:

```json
{
  "error": "validation failed",
  "errors": [
    { "field": "age", "rule": "gte", "param": "18", "message": "must be at least 18" },
    { "field": "address.city", "rule": "required", "message": "is required" }
  ]
}
```

Nested fields are named `address.city`, `items[1].qty` or `extra[home].city`.

`param` is the rule's value as written in the tag: `"18"` for `gte=18`, `"a b c"` for `oneof=a b c`, the expression for `pattern=`, and for file fields the `maxsize` or `accept` value. A rule without a value (`required`, `email`, ...) has no `param`. The `message` is in English; a frontend that shows its own language builds the text from `rule` and `param`, so the number is still written only once, in the Go tag:

```ts
const text = e.rule === "max" ? `Maksimal ${e.param} karakter` : e.message;
```

Before validation, a request that cannot be read is answered `400`: malformed JSON, a parameter that does not fit its type, and any string (path, query, header, cookie, form field or JSON) that contains a NUL character or invalid UTF-8. Neither is ever meaningful text, and databases refuse both, so they would otherwise end as a `500`. A `[]byte` field (base64 in JSON) may hold any byte.

Validation stops after 100 errors, and only those are listed, in the order of the fields. Without a limit, a 1 MiB body of empty objects made the server build a 25 MB response. Change it with `app.SetMaxValidationErrors(n)` before the server starts; `0` means no limit. The Go client returns it as `*aemeath.HTTPError` with `Errors`, and the generated TypeScript `ApiError` has an `errors` array.

## Rules to know

- Rules other than `required` only run when a value was provided.
  - In a **JSON body**, a key that is present is provided, even when it is empty: `{"website": ""}` fails `url`, `{"tags": []}` fails `min=1`, `{"kind": 0}` fails `oneof=1 2`. Leave the key out, or send `null`, for "no value".
  - In **forms and query strings**, an empty value counts as not sent, because an HTML form always submits its empty inputs. A `0` is not empty: `?page=0` fails `min=1`, as `{"page": 0}` does.
  - The generated Zod schemas do the same: `getUsersQuerySchema` and `...FormSchema` accept `""` for an optional text field, `...BodySchema` does not.
- A scalar (`int`, `bool`, `float`) with `required` must be a pointer, so "not sent" differs from "sent as zero". Aemeath **panics at startup** otherwise, and for unknown or misapplied rules (`min` on a bool, a bad regex, ...).
- For checks only your handler can make: `return aemeath.ValidationError(aemeath.FieldError{Field: "email", Rule: "unique", Message: "is already taken"})`.

## One definition, everywhere

The same tags produce the OpenAPI constraints, the TypeScript types and JSDoc, and the Zod schemas (`schemas.ts`), so a browser form can enforce exactly what the server enforces.
