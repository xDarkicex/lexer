package parser

import (
	"bytes"
	"fmt"

	"github.com/xDarkicex/lexer"
)

func (p *Parser) isCypherUnwind() bool {
	return p.curr.Kind == lexer.KindIdentifier &&
		bytes.EqualFold(p.src[p.curr.Start:p.curr.End], []byte("unwind"))
}

func (p *Parser) takeCypherIdentifier() NodeRef {
	id := Identifier{ID: int32(len(p.doc.Identifiers)), Start: p.curr.Start, End: p.curr.End}
	p.doc.Identifiers = append(p.doc.Identifiers, id)
	p.advance()
	return NodeRef{Kind: NodeKindIdentifier, ID: id.ID}
}

func (p *Parser) parseCypherUnwind() (WithClause, error) {
	p.advance()
	p.cypherRich = true
	expr, err := p.parseExpr(0)
	if err != nil {
		return WithClause{}, fmt.Errorf("UNWIND: %w", err)
	}
	if err := p.expect(lexer.KindAs); err != nil {
		return WithClause{}, fmt.Errorf("UNWIND: %w", err)
	}
	if !isColumnToken(p.curr.Kind) {
		return WithClause{}, fmt.Errorf("UNWIND requires an alias")
	}
	return WithClause{UnwindExpr: expr, UnwindAlias: p.takeCypherIdentifier()}, nil
}

func (p *Parser) cypherExpr(operator string, operands ...NodeRef) NodeRef {
	p.cypherRich = true
	ref := NodeRef{Kind: NodeKindCypherExpression, ID: int32(len(p.doc.CypherExpressions))}
	p.doc.CypherExpressions = append(p.doc.CypherExpressions, CypherExpression{operator, operands})
	return ref
}

func (p *Parser) parseCypherList() (NodeRef, error) {
	p.advance() // [
	if isColumnToken(p.curr.Kind) && p.next.Kind == lexer.KindIn {
		local := p.takeCypherIdentifier()
		p.advance() // IN
		input, err := p.parseExpr(0)
		if err != nil {
			return NodeRef{}, err
		}
		var filter, projection NodeRef
		if p.curr.Kind == lexer.KindWhere {
			p.advance()
			filter, err = p.parseExpr(0)
			if err != nil {
				return NodeRef{}, err
			}
		}
		if p.curr.Kind == lexer.KindPipe {
			p.advance()
			projection, err = p.parseExpr(0)
			if err != nil {
				return NodeRef{}, err
			}
		}
		if err := p.expect(lexer.KindRightBracket); err != nil {
			return NodeRef{}, err
		}
		return p.cypherExpr("comprehension", input, local, filter, projection), nil
	}
	var items []NodeRef
	if p.curr.Kind != lexer.KindRightBracket {
		for {
			item, err := p.parseExpr(0)
			if err != nil {
				return NodeRef{}, err
			}
			items = append(items, item)
			if p.curr.Kind != lexer.KindComma {
				break
			}
			p.advance()
		}
	}
	if err := p.expect(lexer.KindRightBracket); err != nil {
		return NodeRef{}, err
	}
	return p.cypherExpr("list", items...), nil
}

func (p *Parser) parseCypherKey() (NodeRef, error) {
	if !isIdentifierLike(p.curr.Kind) {
		return NodeRef{}, fmt.Errorf("expected Cypher property name")
	}
	return p.takeCypherIdentifier(), nil
}

func (p *Parser) parseCypherMap() (NodeRef, error) {
	p.advance() // {
	var fields []NodeRef
	if p.curr.Kind != lexer.KindRightBrace {
		for {
			key, err := p.parseCypherKey()
			if err != nil {
				return NodeRef{}, err
			}
			if err := p.expect(lexer.KindColon); err != nil {
				return NodeRef{}, err
			}
			value, err := p.parseExpr(0)
			if err != nil {
				return NodeRef{}, err
			}
			fields = append(fields, key, value)
			if p.curr.Kind != lexer.KindComma {
				break
			}
			p.advance()
		}
	}
	if err := p.expect(lexer.KindRightBrace); err != nil {
		return NodeRef{}, err
	}
	return p.cypherExpr("map", fields...), nil
}

func (p *Parser) atCypherSlice() bool {
	return p.curr.Kind == lexer.KindDot && p.next.Kind == lexer.KindDot
}

func (p *Parser) parseCypherSubscript(input NodeRef) (NodeRef, error) {
	p.advance() // [
	var first, end NodeRef
	var err error
	if !p.atCypherSlice() {
		first, err = p.parseExpr(0)
		if err != nil {
			return NodeRef{}, err
		}
	}
	slice := p.atCypherSlice()
	if slice {
		p.advance()
		p.advance()
		if p.curr.Kind != lexer.KindRightBracket {
			end, err = p.parseExpr(0)
			if err != nil {
				return NodeRef{}, err
			}
		}
	}
	if err := p.expect(lexer.KindRightBracket); err != nil {
		return NodeRef{}, err
	}
	if slice {
		return p.cypherExpr("slice", input, first, end), nil
	}
	return p.cypherExpr("index", input, first), nil
}

func (p *Parser) isCypherRemove() bool {
	return p.curr.Kind == lexer.KindIdentifier && bytes.EqualFold(p.src[p.curr.Start:p.curr.End], []byte("remove"))
}

func (p *Parser) parseCypherWrite() (CypherWriteClause, error) {
	write := CypherWriteClause{SetStart: int32(len(p.doc.MergeAssignments))}
	for p.curr.Kind == lexer.KindCreate {
		p.advance()
		for {
			path, err := p.parseCypherPath()
			if err != nil {
				return write, fmt.Errorf("CREATE pattern: %w", err)
			}
			write.CreatePaths = append(write.CreatePaths, path)
			if p.curr.Kind != lexer.KindComma {
				break
			}
			p.advance()
		}
	}
	for p.curr.Kind == lexer.KindSet || p.isCypherRemove() {
		remove := p.isCypherRemove()
		p.advance()
		for {
			assignment, err := p.parseCypherAssignment(remove)
			if err != nil {
				return write, err
			}
			p.doc.MergeAssignments = append(p.doc.MergeAssignments, assignment)
			if p.curr.Kind != lexer.KindComma {
				break
			}
			p.advance()
		}
	}
	write.SetCount = int32(len(p.doc.MergeAssignments)) - write.SetStart
	if p.curr.Kind == lexer.KindDetach {
		write.Detach = true
		p.advance()
		if p.curr.Kind != lexer.KindDelete {
			return write, fmt.Errorf("expected DELETE after DETACH")
		}
	}
	if p.curr.Kind == lexer.KindDelete {
		p.advance()
		for {
			if !isColumnToken(p.curr.Kind) {
				return write, fmt.Errorf("DELETE requires a graph alias")
			}
			write.DeleteTargets = append(write.DeleteTargets, p.takeCypherIdentifier())
			if p.curr.Kind != lexer.KindComma {
				break
			}
			p.advance()
		}
	}
	return write, nil
}

func (p *Parser) parseCypherAssignment(remove bool) (MergeAssignment, error) {
	if !isColumnToken(p.curr.Kind) {
		return MergeAssignment{}, fmt.Errorf("SET or REMOVE requires an entity alias")
	}
	target := p.takeCypherIdentifier()
	assignment := MergeAssignment{Column: target}
	if p.curr.Kind == lexer.KindDot {
		p.advance()
		if !isIdentifierLike(p.curr.Kind) {
			return assignment, fmt.Errorf("expected a graph property name")
		}
		column := &p.doc.Identifiers[target.ID]
		column.QualStart, column.QualEnd = column.Start, column.End
		column.Start, column.End = p.curr.Start, p.curr.End
		p.advance()
		if remove {
			assignment.CypherMode = "remove"
			return assignment, nil
		}
	} else if remove {
		return assignment, fmt.Errorf("unsupported REMOVE target: expected alias.property")
	} else if p.curr.Kind == lexer.KindPlus && p.next.Kind == lexer.KindEquals {
		assignment.CypherMode = "merge_map"
		p.advance()
	} else {
		assignment.CypherMode = "replace_map"
	}
	if err := p.expect(lexer.KindEquals); err != nil {
		return assignment, fmt.Errorf("SET: %w", err)
	}
	value, err := p.parseExpr(0)
	assignment.Value = value
	return assignment, err
}

// The vector operators also accept the SQL source-backed numeric vector literal.
func (p *Parser) parseVectorArgument() (NodeRef, error) {
	if !p.cypher || p.curr.Kind != lexer.KindLeftBracket {
		return p.parseExpr(0)
	}
	p.cypher = false
	defer func() { p.cypher = true }()
	return p.parseExpr(0)
}

// A Cypher list may begin with a parenthesized expression. A relationship
// following the first closing parenthesis distinguishes a pattern.
func (p *Parser) cypherPatternComprehensionAhead() bool {
	scanner := p.scanner
	depth := 1
	for depth > 0 {
		token, ok := scanner.Next()
		if !ok || token.Kind == lexer.KindEOF {
			return false
		}
		switch token.Kind {
		case lexer.KindLeftParen:
			depth++
		case lexer.KindRightParen:
			depth--
		}
	}
	for {
		token, ok := scanner.Next()
		if !ok {
			return false
		}
		switch token.Kind {
		case lexer.KindWhitespace:
			continue
		case lexer.KindDash, lexer.KindArrowLeft, lexer.KindArrowRight:
			return true
		default:
			return false
		}
	}
}

func (p *Parser) isCypherCall() bool {
	return p.curr.Kind == lexer.KindIdentifier && p.next.Kind == lexer.KindLeftBrace &&
		bytes.EqualFold(p.src[p.curr.Start:p.curr.End], []byte("call"))
}

func (p *Parser) parseSQLGraphCall() (NodeRef, error) {
	start := p.curr.Start
	call, err := p.parseCypherGraphSubquery("call")
	if err != nil {
		return NodeRef{}, err
	}
	if p.curr.Kind == lexer.KindAs {
		p.advance()
	}
	if !isColumnToken(p.curr.Kind) {
		return NodeRef{}, fmt.Errorf("SQL CALL requires a relation alias")
	}
	table := TableExpr{ID: int32(len(p.doc.TableExprs)), Start: start, End: p.curr.Start,
		Alias: p.curr.Start, AliasEnd: p.curr.End, IsDerived: true,
		Derived: p.doc.SubqueryExprs[call.ID].Stmt, CallGraph: call,
	}
	p.advance()
	p.doc.TableExprs = append(p.doc.TableExprs, table)
	return NodeRef{Kind: NodeKindTableExpr, ID: table.ID}, nil
}

func (p *Parser) parseCypherGraphSubquery(mode string) (NodeRef, error) {
	p.advance() // EXISTS, COUNT, or CALL
	p.advance() // {
	stmt, err := p.parseCypherReadMatch()
	if err != nil {
		return NodeRef{}, err
	}
	if mode == "call" && p.doc.SelectStmts[stmt.ID].ProjectionsCount == 0 {
		return NodeRef{}, fmt.Errorf("read-only CALL requires RETURN")
	}
	branch := stmt
	for p.curr.Kind == lexer.KindUnion {
		if p.doc.SelectStmts[branch.ID].ProjectionsCount == 0 {
			return NodeRef{}, fmt.Errorf("UNION branches in graph blocks require RETURN")
		}
		p.advance()
		all := p.curr.Kind == lexer.KindAll
		if all || p.curr.Kind == lexer.KindDistinct {
			p.advance()
		}
		next, err := p.parseCypherReadMatch()
		if err != nil {
			return NodeRef{}, err
		}
		if p.doc.SelectStmts[next.ID].ProjectionsCount != p.doc.SelectStmts[stmt.ID].ProjectionsCount {
			return NodeRef{}, fmt.Errorf("UNION branches in graph blocks require matching projections")
		}
		current := &p.doc.SelectStmts[branch.ID]
		current.SetOp, current.SetOpAll, current.UnionNext = SetOpUnion, all, next
		branch = next
	}
	if p.curr.Kind != lexer.KindRightBrace {
		return NodeRef{}, fmt.Errorf("unsupported clause after MATCH in graph subquery")
	}
	p.advance()
	p.cypherRich = p.cypherRich || p.cypher
	ref := NodeRef{Kind: NodeKindSubqueryExpr, ID: int32(len(p.doc.SubqueryExprs))}
	p.doc.SubqueryExprs = append(p.doc.SubqueryExprs, SubqueryExpr{ID: ref.ID, Stmt: stmt, Exists: mode == "exists", GraphMode: mode})
	return ref, nil
}

func (p *Parser) parseCypherReadMatch() (NodeRef, error) {
	if p.depth >= maxParseDepth {
		return NodeRef{}, errParseDepth
	}
	p.depth++
	defer func() { p.depth-- }()
	if !p.isCypherMatch() {
		return NodeRef{}, fmt.Errorf("unsupported graph subquery: expected MATCH")
	}
	saved := p.cypherReadBlock
	p.cypherReadBlock = true
	stmt, err := p.parseCypherMatchStmt()
	p.cypherReadBlock = saved
	if err != nil {
		return NodeRef{}, err
	}
	if stmt.Kind != NodeKindSelectStmt || p.doc.SelectStmts[stmt.ID].CypherWrite != nil {
		return NodeRef{}, fmt.Errorf("unsupported write in graph subquery")
	}
	return stmt, nil
}

func (p *Parser) cypherStringOperator() (string, int) {
	if p.curr.Kind == lexer.KindCypherRegex {
		return "regex", 1
	}
	if p.curr.Kind != lexer.KindIdentifier {
		return "", 0
	}
	word := p.src[p.curr.Start:p.curr.End]
	if bytes.EqualFold(word, []byte("contains")) {
		return "contains", 1
	}
	if p.next.Kind == lexer.KindWith {
		if bytes.EqualFold(word, []byte("starts")) {
			return "starts", 2
		}
		if bytes.EqualFold(word, []byte("ends")) {
			return "ends", 2
		}
	}
	return "", 0
}
