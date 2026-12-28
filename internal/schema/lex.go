// Package schema reads CREATE TABLE statements, in the form that sqlite3
// .schema, pg_dump --schema-only and mysqldump --no-data print them.
//
// Reading the text and not the database means no drivers, no passwords and no
// network, and it works for any database that can describe itself in SQL.
package schema

import "strings"

type kind int

const (
	word kind = iota
	quoted
	str
	number
	punct
)

type token struct {
	kind kind
	text string // lower case for words, unquoted for names and strings
	raw  string
}

func (t token) is(s string) bool { return (t.kind == word || t.kind == punct) && t.text == s }

func lex(sql string) []token {
	var out []token
	i := 0
	until := func(open, end string) string {
		start := i + len(open)
		if j := strings.Index(sql[start:], end); j >= 0 {
			i = start + j + len(end)
			return sql[start : start+j]
		}
		i = len(sql)
		return sql[start:]
	}
	for i < len(sql) {
		c := sql[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case strings.HasPrefix(sql[i:], "--"), c == '#':
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
		case strings.HasPrefix(sql[i:], "/*"):
			until("/*", "*/")
		case c == '\'':
			var b strings.Builder
			for i++; i < len(sql); i++ {
				if sql[i] == '\'' {
					if i+1 < len(sql) && sql[i+1] == '\'' {
						i++
					} else {
						break
					}
				}
				b.WriteByte(sql[i])
			}
			i++
			out = append(out, token{str, b.String(), b.String()})
		case c == '"' || c == '`':
			s := until(string(c), string(c))
			out = append(out, token{quoted, s, s})
		case c == '[' && (len(out) == 0 || !out[len(out)-1].is("array")):
			s := until("[", "]")
			out = append(out, token{quoted, s, s})
		case c >= '0' && c <= '9':
			j := i
			for j < len(sql) && (sql[j] >= '0' && sql[j] <= '9' || sql[j] == '.') {
				j++
			}
			out = append(out, token{number, sql[i:j], sql[i:j]})
			i = j
		case isWord(c):
			j := i
			for j < len(sql) && (isWord(sql[j]) || sql[j] >= '0' && sql[j] <= '9' || sql[j] == '$') {
				j++
			}
			out = append(out, token{word, strings.ToLower(sql[i:j]), sql[i:j]})
			i = j
		default:
			n := 1
			for _, op := range []string{"::", "<=", ">=", "<>", "!="} {
				if strings.HasPrefix(sql[i:], op) {
					n = 2
				}
			}
			out = append(out, token{punct, sql[i : i+n], sql[i : i+n]})
			i += n
		}
	}
	return out
}

func isWord(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
