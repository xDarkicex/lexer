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

func (p *Parser) parseCypherWrite() (CypherWriteClause, error) {
	var write CypherWriteClause
	if p.curr.Kind == lexer.KindSet {
		p.advance()
		write.SetStart = int32(len(p.doc.MergeAssignments))
		if err := p.parseMergeAssignmentList(); err != nil {
			return write, err
		}
		write.SetCount = int32(len(p.doc.MergeAssignments)) - write.SetStart
	}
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
