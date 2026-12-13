package parser

import (
	"slices"
	"testing"
)

func TestParseCypherMatchClausePredicates(t *testing.T) {
	var doc QueryDoc
	query := []byte("MATCH (a) WHERE a.x = 1 MATCH (b), (c) WHERE c.y = 2 RETURN c")
	if err := Parse(query, &doc); err != nil {
		t.Fatal(err)
	}
	stmt := doc.SelectStmts[0]
	paths, ends, wheres := doc.MultiPathMatchClauses(stmt.FromTable)
	if len(paths) != 3 || !slices.Equal(ends, []int{1, 3}) || len(wheres) != 2 ||
		wheres[0].Kind != NodeKindBinaryExpr || wheres[1].Kind != NodeKindBinaryExpr ||
		wheres[0] == wheres[1] || stmt.WhereExpr != wheres[1] {
		t.Fatalf("paths=%+v ends=%v wheres=%+v final=%+v", paths, ends, wheres, stmt.WhereExpr)
	}
	if err := Parse([]byte("MATCH (a) WHERE a.x = 1 RETURN a"), &doc); err != nil {
		t.Fatal(err)
	}
	stmt = doc.SelectStmts[0]
	if stmt.FromTable.Kind != NodeKindGraphTable || stmt.WhereExpr.Kind != NodeKindBinaryExpr || doc.HasMultiPathMatchSource() {
		t.Fatalf("single-path shape changed: %+v", stmt)
	}
}

func TestParseGroupedCypherMatchAfterWith(t *testing.T) {
	var doc QueryDoc
	if err := Parse([]byte("MATCH (a) WITH a AS x MATCH (x), (b) WHERE b.y = 1 MATCH (c) WITH c MATCH (d) WHERE d.y = 2 RETURN d"), &doc); err != nil {
		t.Fatal(err)
	}
	stmt := doc.SelectStmts[0]
	with := doc.WithClauses[stmt.PipeWithStart]
	paths, ends, wheres := doc.MultiPathMatchClauses(doc.MultiPathMatchAfterWith(with.ID))
	if stmt.FromTable.Kind != NodeKindGraphTable || !doc.HasMultiPathMatchSource() ||
		with.MatchPath.Kind != NodeKindUnknown || len(paths) != 3 || !slices.Equal(ends, []int{2, 3}) ||
		len(wheres) != 2 || wheres[0].Kind != NodeKindBinaryExpr || wheres[1].Kind != NodeKindUnknown {
		t.Fatalf("grouped WITH MATCH: %+v %+v %+v", paths, ends, wheres)
	}
	second := doc.WithClauses[stmt.PipeWithStart+1]
	if second.MatchPattern.Kind != NodeKindUnknown || second.MatchPath.Kind != NodeKindMatchPath || second.MatchWhere.Kind != NodeKindBinaryExpr {
		t.Fatalf("single-path WITH MATCH: %+v", second)
	}
	query := []byte("MATCH (a) WITH a MATCH p = shortestPath((a)-->(b)) RETURN p")
	if err := Parse(query, &doc); err != nil {
		t.Fatal(err)
	}
	paths, ends, wheres = doc.MultiPathMatchClauses(doc.MultiPathMatchAfterWith(0))
	if len(paths) != 1 || !slices.Equal(ends, []int{1}) || len(wheres) != 1 {
		t.Fatalf("named path after WITH: %+v %+v %+v", paths, ends, wheres)
	}
	path := doc.MatchPaths[paths[0].ID]
	if !path.Shortest || string(query[path.PathAlias:path.PathAliasEnd]) != "p" {
		t.Fatalf("path alias or shortestPath lost: %+v", path)
	}
}

func FuzzParseCypherMatchClauses(f *testing.F) {
	for _, seed := range []string{
		"MATCH (a) WHERE a.x = 1 MATCH (b), (c) RETURN c",
		"MATCH (a), (b) WHERE a.x = b.x MATCH (b)-->(c) WHERE c.y = 2 RETURN c",
		"MATCH (a) WITH a MATCH (a), (b) WHERE b.x = 1 MATCH (c) WITH c MATCH (d) RETURN d",
		"EXPLAIN MATCH (a) OPTIONAL MATCH p = (a)-[:R*1..2]->(b), (c) RETURN p",
		"MATCH (a), (b) WHERE a.id = 1 MATCH (c) WHERE c.id = 2 MERGE (b)-[:R]->(c)",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 4096 {
			return
		}
		var doc QueryDoc
		if err := Parse([]byte(source), &doc); err != nil {
			return
		}
		for _, pattern := range doc.MatchPatterns {
			if len(pattern.ClauseEnds) != len(pattern.ClauseWheres) || len(pattern.ClauseEnds) == 0 {
				t.Fatalf("clause/predicate count mismatch: %+v", pattern)
			}
			if len(pattern.ClauseOptional) != 0 && len(pattern.ClauseOptional) != len(pattern.ClauseEnds) {
				t.Fatalf("optional flag count differs from clause count: %+v", pattern)
			}
			last := 0
			for _, end := range pattern.ClauseEnds {
				if end <= last || end > len(pattern.Paths) {
					t.Fatalf("invalid clause end %d after %d in %+v", end, last, pattern)
				}
				last = end
			}
			if last != len(pattern.Paths) {
				t.Fatalf("unassigned paths: %+v", pattern)
			}
			var previous int32 = -1
			for _, ref := range pattern.Paths {
				if ref.Kind != NodeKindMatchPath || ref.ID <= previous || int(ref.ID) >= len(doc.MatchPaths) {
					t.Fatalf("path out of range or source order: %+v after %d", ref, previous)
				}
				previous = ref.ID
			}
		}
	})
}
