package parser

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseInvalidInsertColumnList(t *testing.T) {
	var doc QueryDoc
	for _, list := range []string{"(0)", "(a, 'b')", "(a, *)", "(a"} {
		if err := Parse([]byte("INSERT INTO t"+list), &doc); err == nil || !strings.Contains(err.Error(), "INSERT column list") {
			t.Errorf("column list %q: got %v, want a column-list error", list, err)
		}
	}
	if err := Parse([]byte("INSERT INTO t(a, b) VALUES (1, 2)"), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.InsertStmts) != 1 || len(doc.InsertStmts[0].Columns) != 2 {
		t.Fatalf("unexpected INSERT AST: %#v", doc.InsertStmts)
	}
}

func TestParseNestingLimit(t *testing.T) {
	var doc QueryDoc
	for _, prefix := range []string{"(", "(SELECT ", "EXISTS (SELECT ", "abs(", "SUM("} {
		for _, depth := range []int{8, maxParseDepth + 1} {
			query := "SELECT " + strings.Repeat(prefix, depth) + "1" + strings.Repeat(")", depth)
			err := Parse([]byte(query), &doc)
			if depth < maxParseDepth && err != nil || depth > maxParseDepth && !errors.Is(err, errParseDepth) {
				t.Errorf("prefix %q at depth %d: %v", prefix, depth, err)
			}
		}
	}
	if err := Parse([]byte("SELECT "+strings.Repeat("1 UNION ALL SELECT ", maxParseDepth)+"1"), &doc); !errors.Is(err, errParseDepth) {
		t.Errorf("set operation depth: %v", err)
	}
	if err := Parse([]byte("SELECT 1"), &doc); err != nil {
		t.Fatalf("query document reuse: %v", err)
	}
}

func TestParseSubqueryErrors(t *testing.T) {
	var doc QueryDoc
	for _, query := range []string{"SELECT (SELECT FROM)", "SELECT (SELECT 1", "SELECT SUM((SELECT FROM))"} {
		if err := Parse([]byte(query), &doc); err == nil || !strings.Contains(err.Error(), "subquery:") {
			t.Errorf("%q: got %v, want a subquery error", query, err)
		}
		if len(doc.SubqueryExprs) != 0 || len(doc.Projections) != len(doc.SelectStmts) {
			t.Errorf("%q: unexpected subquery, projection, or SELECT nodes", query)
		}
	}
}

func TestParseNestedProjectionRanges(t *testing.T) {
	src := []byte("SELECT 11, (SELECT 21, (SELECT 31), 22), 12 FROM (SELECT 41) AS t UNION SELECT 51, 52")
	var doc QueryDoc
	if err := Parse(src, &doc); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"31"}, {"21", "subquery", "22"}, {"41"}, {"51", "52"}, {"11", "subquery", "12"}}
	if len(doc.SelectStmts) != len(want) {
		t.Fatalf("got %d SELECT statements, want %d", len(doc.SelectStmts), len(want))
	}
	var start int32
	for i, stmt := range doc.SelectStmts {
		if stmt.ID != int32(i) || stmt.ProjectionsStart != start {
			t.Fatalf("unexpected SELECT ID or projection start: %#v", stmt)
		}
		var got []string
		for pos := start; pos < start+stmt.ProjectionsCount; pos++ {
			projection := doc.Projections[pos]
			if projection.ID != pos {
				t.Fatalf("projection at %d has ID %d", pos, projection.ID)
			}
			switch projection.Expr.Kind {
			case NodeKindNumber:
				n := doc.Numbers[projection.Expr.ID]
				got = append(got, string(src[n.Start:n.End]))
			case NodeKindSubqueryExpr:
				got = append(got, "subquery")
			default:
				t.Fatalf("unexpected projection: %#v", projection)
			}
		}
		if !slices.Equal(got, want[i]) {
			t.Errorf("SELECT %d projections = %v, want %v", i, got, want[i])
		}
		start += stmt.ProjectionsCount
	}
}

func TestParseCaseInsensitiveDuplicateNames(t *testing.T) {
	var doc QueryDoc
	for _, tc := range []struct{ query, want string }{
		{`WITH cte AS (SELECT 1), CTE AS (SELECT 2) SELECT 3`, `duplicate CTE name "CTE"`},
		{`SELECT 1 WINDOW k AS (), "K" AS ()`, `duplicate named window "K"`},
	} {
		if err := Parse([]byte(tc.query), &doc); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.query, err, tc.want)
		}
	}
}

func TestParseNestedNamedWindowsHaveSeparateScopes(t *testing.T) {
	src := []byte(`SELECT ROW_NUMBER() OVER "K" FROM (SELECT ROW_NUMBER() OVER k WINDOW k AS ()) AS t WINDOW K AS ()`)
	var doc QueryDoc
	if err := Parse(src, &doc); err != nil {
		t.Fatal(err)
	}
	for i, stmt := range doc.SelectStmts {
		if stmt.WindowDefsStart != int32(i) || stmt.WindowDefsCount != 1 {
			t.Fatalf("SELECT %d has window range (%d, %d)", i, stmt.WindowDefsStart, stmt.WindowDefsCount)
		}
		projection := doc.Projections[stmt.ProjectionsStart]
		if got := doc.FunctionExprs[projection.Expr.ID].WindowID; got != doc.NamedWindows[i].SpecID {
			t.Fatalf("SELECT %d resolved to window %d, want %d", i, got, doc.NamedWindows[i].SpecID)
		}
	}
}

func TestParseWindowSpecificationContainingSubquery(t *testing.T) {
	src := []byte("SELECT ROW_NUMBER() OVER outer_window WINDOW outer_window AS (ORDER BY (SELECT ROW_NUMBER() OVER inner_window WINDOW inner_window AS ()))")
	var doc QueryDoc
	if err := Parse(src, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.WindowSpecs) != 2 || doc.FunctionExprs[0].WindowID != 1 || doc.FunctionExprs[1].WindowID != 0 {
		t.Fatalf("unexpected window bindings: %#v", doc.FunctionExprs)
	}
}

func TestParseAnonymousCypherEdges(t *testing.T) {
	var doc QueryDoc
	for _, tc := range []struct {
		edge      string
		direction int8
	}{{"-->", 1}, {" -- ", 0}, {"<--", -1}} {
		if err := Parse([]byte("MATCH (a)"+tc.edge+"(b) RETURN a"), &doc); err != nil {
			t.Fatalf("%q: %v", tc.edge, err)
		}
		if len(doc.Vertexes) != 2 || len(doc.Edges) != 1 || doc.Edges[0].Direction != tc.direction {
			t.Errorf("%q: got %d vertices and edges %#v", tc.edge, len(doc.Vertexes), doc.Edges)
		}
	}
}

func TestParseEdgeQuantifierBounds(t *testing.T) {
	var doc QueryDoc
	for _, edge := range []string{"-[e*1.5..3]->", "-[e*1..65536]->", "-[e]->{1e2,3}", "-[e]->{1,}"} {
		query := "SELECT 1 MATCH (a)" + edge + "(b)"
		if err := Parse([]byte(query), &doc); err == nil || !strings.Contains(err.Error(), "edge quantifier") {
			t.Errorf("%q: got %v, want an edge quantifier error", edge, err)
		}
	}
	if err := Parse([]byte("MATCH (a)-[e]->{00001,65534}(b) RETURN a"), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Edges) != 1 || doc.Edges[0].QuantMin != 1 || doc.Edges[0].QuantMax != 65534 {
		t.Fatalf("unexpected edges: %#v", doc.Edges)
	}
}
