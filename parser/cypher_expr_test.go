package parser

import "testing"

func TestCypherListMapAndUnwindAST(t *testing.T) {
	var doc QueryDoc
	query := "UNWIND [(1), 2, 3][1..] AS x WITH x RETURN {v:[n IN [x,4] WHERE n IN [2,4] | n][0]} AS result"
	if err := Parse([]byte(query), &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.HasMultiPathMatchSource() || len(doc.WithClauses) != 2 {
		t.Fatalf("unexpected UNWIND pipeline: %+v", doc.WithClauses)
	}
	ref, alias := doc.CypherUnwind(0)
	operator, children := doc.CypherExpressionParts(ref)
	if alias.Kind != NodeKindIdentifier || operator != "slice" || len(children) != 3 || children[2].Kind != NodeKindUnknown {
		t.Fatalf("unexpected UNWIND expression: %s %+v", operator, children)
	}
	stmt := doc.SelectStmts[0]
	projection := doc.Projections[stmt.ProjectionsStart]
	start, end := projection.CypherProjectionSpan()
	if got := query[start:end]; got != "{v:[n IN [x,4] WHERE n IN [2,4] | n][0]} " {
		t.Fatalf("projection source = %q", got)
	}
	if err := Parse([]byte("SELECT value[0] FROM t"), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.CypherExpressions) != 0 || doc.HasMultiPathMatchSource() {
		t.Fatal("Cypher AST arena leaked into the next query")
	}
}

func FuzzParseCypherPipelineValues(f *testing.F) {
	for _, query := range []string{
		"UNWIND [1,2,3][1..-1] AS n RETURN {val:n}",
		"OPTIONAL MATCH p=(a)-[*1..3]->(b) WITH p UNWIND nodes(p) AS n RETURN n",
		"MATCH (a),(b) SET a.value = [x IN [1,2] | x+1] DELETE b",
		"EXPLAIN MATCH (a),(b) MERGE (a)-[:R]->(b) ON MATCH SET b.val = a.val",
	} {
		f.Add(query)
	}
	f.Fuzz(func(t *testing.T, source string) {
		var doc QueryDoc
		if err := Parse([]byte(source), &doc); err != nil {
			return
		}
		for _, expression := range doc.CypherExpressions {
			for _, ref := range expression.Operands {
				if ref.Kind == NodeKindCypherExpression && (ref.ID < 0 || int(ref.ID) >= len(doc.CypherExpressions)) {
					t.Fatalf("expression points outside arena: %+v", ref)
				}
			}
		}
		for _, stmt := range doc.SelectStmts {
			if stmt.PipeWithCount > 0 && (stmt.PipeWithStart < 0 || int(stmt.PipeWithStart+stmt.PipeWithCount) > len(doc.WithClauses)) {
				t.Fatalf("pipeline points outside arena: %+v", stmt)
			}
		}
	})
}
