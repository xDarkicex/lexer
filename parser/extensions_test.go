package parser

import "testing"

func TestParseCreateTableUniqueConstraints(t *testing.T) {
	sql := `CREATE TABLE agents (
		id TEXT PRIMARY KEY,
		workspace_id TEXT NOT NULL,
		handle TEXT NOT NULL,
		email TEXT NOT NULL,
		CONSTRAINT agents_ws_handle_uniq UNIQUE (workspace_id, handle),
		UNIQUE (email)
	)`
	var doc QueryDoc
	if err := Parse([]byte(sql), &doc); err != nil {
		t.Fatalf("Parse error = %v", err)
	}
	if len(doc.CreateTableStmts) != 1 {
		t.Fatalf("CreateTableStmts = %d, want 1", len(doc.CreateTableStmts))
	}
	ucs := doc.CreateTableStmts[0].UniqueConstraints
	if len(ucs) != 2 {
		t.Fatalf("UniqueConstraints = %d, want 2", len(ucs))
	}
	if got := sql[ucs[0].NameStart:ucs[0].NameEnd]; got != "agents_ws_handle_uniq" {
		t.Errorf("uc[0].Name = %q, want agents_ws_handle_uniq", got)
	}
	if len(ucs[0].Columns) != 2 {
		t.Fatalf("len(uc[0].Columns) = %d, want 2", len(ucs[0].Columns))
	}
	if got := sql[ucs[0].Columns[0].Start:ucs[0].Columns[0].End]; got != "workspace_id" {
		t.Errorf("uc[0].Columns[0] = %q, want workspace_id", got)
	}
	if got := sql[ucs[0].Columns[1].Start:ucs[0].Columns[1].End]; got != "handle" {
		t.Errorf("uc[0].Columns[1] = %q, want handle", got)
	}
	if ucs[1].NameStart != 0 || len(ucs[1].Columns) != 1 {
		t.Errorf("uc[1] = %+v, want unnamed single-col unique", ucs[1])
	}
}

func TestParseCreateEdgeTypeKeywordName(t *testing.T) {
	sql := `CREATE EDGE TYPE REFERENCES`
	var doc QueryDoc
	if err := Parse([]byte(sql), &doc); err != nil {
		t.Fatalf("Parse(%q) error = %v", sql, err)
	}
	if len(doc.CreateEdgeTypeStmts) != 1 {
		t.Fatalf("CreateEdgeTypeStmts = %d, want 1", len(doc.CreateEdgeTypeStmts))
	}
	st := doc.CreateEdgeTypeStmts[0]
	if got := sql[st.NameStart:st.NameEnd]; got != "REFERENCES" {
		t.Errorf("edge type name = %q, want REFERENCES", got)
	}
}

func TestParseInsertGraphEdgesParamProperties(t *testing.T) {
	sql := `INSERT INTO GRAPH_EDGES (source, type, target, properties) VALUES ($src, $typ, $dst, $props)`
	var doc QueryDoc
	if err := Parse([]byte(sql), &doc); err != nil {
		t.Fatalf("Parse(%q) error = %v", sql, err)
	}
	if len(doc.InsertGraphEdgeStmts) != 1 {
		t.Fatalf("InsertGraphEdgeStmts = %d, want 1", len(doc.InsertGraphEdgeStmts))
	}
	st := doc.InsertGraphEdgeStmts[0]
	if !st.HasProperties || st.PropertiesExpr.Kind != NodeKindIdentifier {
		t.Errorf("HasProperties=%v PropertiesExpr=%+v, want true + Identifier($props)", st.HasProperties, st.PropertiesExpr)
	}
}

func TestParseMatchPipeOrEdgeTypesAndKeyword(t *testing.T) {
	sql := `MATCH (a)-[:DISPUTES|SUPERSEDES|REFERENCES]->(b) RETURN a.id, b.id`
	var doc QueryDoc
	if err := Parse([]byte(sql), &doc); err != nil {
		t.Fatalf("Parse(%q) error = %v", sql, err)
	}
	if len(doc.Edges) != 1 {
		t.Fatalf("Edges = %d, want 1", len(doc.Edges))
	}
	e := doc.Edges[0]
	if got := sql[e.TypeStart:e.TypeEnd]; got != "DISPUTES" {
		t.Errorf("primary edge type = %q, want DISPUTES", got)
	}
	if len(e.ExtraTypes) != 2 {
		t.Fatalf("ExtraTypes = %d, want 2", len(e.ExtraTypes))
	}
	if got := sql[e.ExtraTypes[0].Start:e.ExtraTypes[0].End]; got != "SUPERSEDES" {
		t.Errorf("ExtraTypes[0] = %q, want SUPERSEDES", got)
	}
	if got := sql[e.ExtraTypes[1].Start:e.ExtraTypes[1].End]; got != "REFERENCES" {
		t.Errorf("ExtraTypes[1] = %q, want REFERENCES", got)
	}
}
