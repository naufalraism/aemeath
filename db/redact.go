package db

import (
	"regexp"
	"strings"
)

// nameWords are the words a database writes before the quoted name of a thing
// of its own, as in: column "age" of relation "users".
var nameWords = map[string]bool{
	"column": true, "field": true, "key": true, "index": true, "constraint": true, "reference": true,
	"table": true, "relation": true, "view": true, "sequence": true, "schema": true, "database": true,
	"type": true, "function": true, "trigger": true, "extension": true, "encoding": true, "statement": true,
	"user": true, "role": true, "name": true,
}

// afterValue is what MySQL and MariaDB write after a value, names included.
var afterValue = regexp.MustCompile(`( for (key|column) '[^']*')?( at row [0-9]+)?$`)

// withoutValues replaces the values in the text of a database error by ***:
// MySQL answers Duplicate entry 'ana@example.com' for key 'users.email', and
// PostgreSQL invalid input syntax for type integer: "ana@example.com". What a
// quote holds counts as a value unless the word before it says it is a name,
// or it is a piece of the statement, which is logged as well.
func withoutValues(text, sql string) string {
	for from := 0; ; {
		i := strings.IndexAny(text[from:], `'"`)
		if i < 0 {
			return text
		}
		i += from
		before := text[:i]
		if before != "" && isWordByte(before[len(before)-1]) {
			from = i + 1 // the apostrophe of a word: doesn't
			continue
		}
		rest := text[i+1:]
		if end := strings.IndexByte(rest, text[i]); end >= 0 && isName(before, rest[:end], sql) {
			from = i + 1 + end + 1
			continue
		}
		// A value may hold quotes itself, so it goes up to the last one.
		tail := afterValue.FindStringIndex(rest)[0]
		if end := strings.LastIndexByte(rest[:tail], text[i]); end >= 0 {
			tail = end
		}
		return text[:i+1] + "***" + rest[tail:]
	}
}

// isName reports whether quoted, which follows before, is not a value.
func isName(before, quoted, sql string) bool {
	if strings.HasSuffix(before, "'@") { // user 'app'@'10.0.0.1'
		return true
	}
	words := strings.TrimRight(before, " ")
	start := len(words)
	for start > 0 && isWordByte(words[start-1]) {
		start--
	}
	switch word := strings.ToLower(words[start:]); word {
	case "near": // a syntax error
		return strings.Contains(sql, quoted)
	case "in": // Unknown column 'x' in 'field list'
		return strings.HasSuffix(quoted, " list") || strings.HasSuffix(quoted, " clause")
	default:
		return nameWords[word]
	}
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b >= 0x80
}
