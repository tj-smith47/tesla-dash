package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// unbounded are the queries that may read a car's whole history, by a piece
// of their text, and why.
var unbounded = map[string]string{
	"max(id)":                                "one look at the end of the primary key",
	"WHERE id > $1":                          "only what was added since the last look, through the primary key",
	"SELECT max(ts) FROM readings WHERE vin": "stops at the first match from the end of the index on vin and ts",
	"min(ts) FROM readings WHERE field = 'Version'":                         "the car sends its version when it changes, a few dozen times a year",
	"FROM readings\n\t\tWHERE field IN ('Location', 'DestinationLocation')": "the areas the map is needed for, once at each start and beside it",
	"FROM ONLY readings ORDER BY ts":                                        "a backup is everything; it is sent row by row",
	"SELECT EXISTS (SELECT FROM readings)":                                  "stops at the first row it finds",
	"NOT EXISTS (SELECT FROM readings r":                                    "one index lookup for each restored row",
}

var (
	readsReadings = regexp.MustCompile(`\b(FROM|JOIN) (ONLY )?readings\b`)
	// An upper bound alone still leaves everything before it.
	bounded = regexp.MustCompile(`\bts >=? |\bLIMIT\b`)
)

// scope is the part of a query that belongs to the table named at i: up to
// the end of its own SELECT, without the queries nested in it.
func scope(sql string, i int) string {
	var out strings.Builder
	depth := 0
	for ; i < len(sql); i++ {
		switch {
		case sql[i] == '(':
			depth++
		case sql[i] == ')':
			depth--
			if depth < 0 {
				return out.String()
			}
		case depth == 0 && strings.HasPrefix(sql[i:], "UNION"):
			return out.String()
		case depth == 0:
			out.WriteByte(sql[i])
		}
	}
	return out.String()
}

// text joins the strings of an expression; a name in it reads as "?".
func text(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		s, _ := strconv.Unquote(e.Value)
		return s
	case *ast.BinaryExpr:
		return text(e.X) + text(e.Y)
	case *ast.Ident:
		return "?"
	}
	return ""
}

// The readings table grows for as long as the car is owned. A query on it
// needs a lower bound on ts or a LIMIT, or a reason above why it is fine
// without. See "Data growth" in CONTRIBUTING.md.
func TestQueriesOnReadingsAreBounded(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	used, queries := map[string]bool{}, 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			_, joined := e.(*ast.BinaryExpr)
			if lit, plain := e.(*ast.BasicLit); !joined && (!plain || lit.Kind != token.STRING) {
				return true
			}
			sql := text(e)
			for _, at := range readsReadings.FindAllStringIndex(sql, -1) {
				queries++
				if bounded.MatchString(scope(sql, at[0])) {
					continue
				}
				near, excused := sql[max(0, at[0]-60):min(len(sql), at[1]+60)], false
				for piece := range unbounded {
					if strings.Contains(near, piece) {
						used[piece], excused = true, true
					}
				}
				if !excused {
					t.Errorf("%s reads readings with no lower bound on ts and no LIMIT:\n%s", set.Position(n.Pos()), near)
				}
			}
			// The parts of a joined string have been read with it.
			return !joined
		})
	}
	if queries < 30 {
		t.Errorf("found only %d queries on readings: has the way they are written changed?", queries)
	}
	for piece := range unbounded {
		if !used[piece] {
			t.Errorf("no query needs the exception for %q any more", piece)
		}
	}
}

func TestUnboundedQueriesAreFound(t *testing.T) {
	for sql, want := range map[string]bool{
		"SELECT value FROM readings WHERE field = 'Gear'":                                                     false,
		"SELECT value FROM readings WHERE ts < $1":                                                            false,
		"SELECT value FROM readings WHERE ts >= $1 AND ts < $2":                                               true,
		"SELECT value FROM readings WHERE field = 'Gear' ORDER BY ts DESC LIMIT 1":                            true,
		"SELECT value FROM readings WHERE x IN (SELECT 1 LIMIT 1)":                                            false,
		"SELECT a FROM readings WHERE field = 'A' UNION ALL SELECT a FROM readings WHERE ts > $1":             false,
		"SELECT DISTINCT ON (field) field, value FROM readings WHERE field = ANY($1) ORDER BY field, ts DESC": false,
	} {
		if got := bounded.MatchString(scope(sql, readsReadings.FindStringIndex(sql)[0])); got != want {
			t.Errorf("bounded %v, want %v: %s", got, want, sql)
		}
	}
}
