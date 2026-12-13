package lexer

import (
	"strconv"
	"strings"
	"testing"
)

func TestScannerSQLStringEscapesRemainOneToken(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{name: "doubled quote", src: "'foo''bar'", want: "foo'bar"},
		{name: "backslash quote", src: "'foo\\'bar'", want: "foo'bar"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(tc.src)
			s := New(src)
			tok, ok := s.Next()
			if !ok || tok.Kind != KindString || tok.End != uint32(len(src)) {
				t.Fatalf("token=%#v ok=%v", tok, ok)
			}
			if _, ok := s.Next(); ok {
				t.Fatal("escaped string was split into multiple tokens")
			}
			var scratch [64]byte
			decoded, ok := DecodeStringLiteralInto(src, tok.Start, tok.End, scratch[:])
			if !ok || string(decoded) != tc.want {
				t.Fatalf("decoded=%q ok=%v want=%q", decoded, ok, tc.want)
			}
		})
	}
}

func TestScannerEscapeStringToken(t *testing.T) {
	src := []byte(`E'line\nnext\tvalue'`)
	s := New(src)
	tok, ok := s.Next()
	if !ok || tok.Kind != KindEscapeString || tok.Start != 1 || tok.End != uint32(len(src)) {
		t.Fatalf("token=%#v ok=%v", tok, ok)
	}
}

func TestScannerScientificNotation(t *testing.T) {
	s := New([]byte("1e5 1.5e-3 2E+4"))
	want := []string{"1e5", "1.5e-3", "2E+4"}
	for i, expected := range want {
		if i > 0 {
			sep, ok := s.Next()
			if !ok || sep.Kind != KindWhitespace {
				t.Fatalf("separator=%#v ok=%v", sep, ok)
			}
		}
		tok, ok := s.Next()
		if !ok || tok.Kind != KindNumber {
			t.Fatalf("token=%#v ok=%v", tok, ok)
		}
		if got := string(s.src[tok.Start:tok.End]); got != expected {
			t.Fatalf("number=%q want=%q", got, expected)
		}
	}
}

func TestScannerErrorIsSticky(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{name: "bare at", src: "@ SELECT"},
		{name: "unrecognized char", src: "; SELECT"},
		{name: "double quote", src: `"foo`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New([]byte(tc.src))
			tok, ok := s.Next()
			if !ok || tok.Kind != KindError {
				t.Fatalf("token=%#v ok=%v", tok, ok)
			}
			if _, ok := s.Next(); ok {
				t.Fatal("scanner continued after KindError")
			}
		})
	}
}

func TestScannerPatternPipe(t *testing.T) {
	s := New([]byte("| SELECT"))
	tok, ok := s.Next()
	if !ok || tok.Kind != KindPipe || tok.Start != 0 || tok.End != 1 {
		t.Fatalf("token=%#v ok=%v", tok, ok)
	}
}

func TestScannerAnonymousEdgeAndLineComment(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want []Token
	}{
		{"(a)-->(b)", []Token{{3, 4, KindDash}, {4, 6, KindArrowRight}}},
		{"(a)--(b)", []Token{{3, 4, KindDash}, {4, 5, KindDash}}},
		{"(a)--> comment", []Token{{3, 14, KindWhitespace}}},
		{"(a)--comment", []Token{{3, 12, KindWhitespace}}},
	} {
		const prefix = "MATCH "
		s := New([]byte(prefix + tc.src))
		for range 5 {
			s.Next()
		}
		for _, want := range tc.want {
			want.Start += uint32(len(prefix))
			want.End += uint32(len(prefix))
			if got, ok := s.Next(); !ok || got != want {
				t.Fatalf("%q: got %v, want %v", tc.src, got, want)
			}
		}
	}
}

func TestScannerParenthesizedSQLLineComments(t *testing.T) {
	for _, query := range []string{
		"SELECT f(x) -- (see note)",
		"SELECT f(x)--(note)",
		"SELECT f(x) --> (note)",
		"MATCH (a)-->(b) RETURN f(a) -- (note)",
		"SELECT shortestPath((a)-->(b)) -- (note)",
	} {
		comment := uint32(strings.LastIndex(query, "--"))
		s := New([]byte(query))
		for {
			tok, ok := s.Next()
			if !ok || tok.Start >= comment {
				want := Token{Start: comment, End: uint32(len(query)), Kind: KindWhitespace}
				if !ok || tok != want {
					t.Fatalf("%q: got %v, want comment %v", query, tok, want)
				}
				break
			}
		}
	}
}

func TestScannerMixedWhitespaceRun(t *testing.T) {
	ws := " \r\n" + strings.Repeat(" \t", 64) + "\r\n" + strings.Repeat(" ", 129) + "\t"
	s := New([]byte(ws + "SELECT"))
	if tok, ok := s.Next(); !ok || tok != (Token{End: uint32(len(ws)), Kind: KindWhitespace}) {
		t.Fatalf("whitespace token=%#v ok=%v", tok, ok)
	}
	if tok, ok := s.Next(); !ok || tok.Kind != KindSelect || tok.Start != uint32(len(ws)) {
		t.Fatalf("SELECT token=%#v ok=%v", tok, ok)
	}
}

func TestScannerLongTokenSpans(t *testing.T) {
	text := strings.Repeat("x", 67)
	for _, tc := range []struct {
		name  string
		input string
		kind  Kind
		start uint32
		tail  uint32 // bytes at the end excluded from the token span
	}{
		{"line comment", "--" + text + "\r" + text + "\n", KindWhitespace, 0, 1},
		{"line comment at EOF", "--" + text, KindWhitespace, 0, 0},
		{"block comment", "/*" + text + "*x" + text + "*/", KindWhitespace, 0, 0},
		{"unterminated block comment", "/*" + text + "*", KindError, 0, 1},
		{"quoted identifier", `"` + text + `""` + text + `"`, KindIdentifier, 1, 1},
		{"unterminated quoted identifier", `"` + text + `""`, KindError, 0, 0},
		{"string literal", `'` + text + `\'` + text + `''` + text + `'`, KindString, 0, 0},
		{"escape literal", `E'` + text + `\'` + text + `''` + text + `'`, KindEscapeString, 1, 0},
		{"unterminated escape literal", `E'` + text + `\`, KindError, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New([]byte(tc.input))
			want := Token{Kind: tc.kind, Start: tc.start, End: uint32(len(tc.input)) - tc.tail}
			if tok, ok := s.Next(); !ok || tok != want {
				t.Fatalf("got %+v, want %+v", tok, want)
			}
			if tc.name == "line comment" {
				newline := Token{Kind: KindWhitespace, Start: want.End, End: want.End + 1}
				if tok, ok := s.Next(); !ok || tok != newline {
					t.Fatalf("got %+v, want newline %+v", tok, newline)
				}
			}
			if tok, ok := s.Next(); ok || tok.Kind != KindEOF {
				t.Fatalf("got unexpected token %+v", tok)
			}
		})
	}
}

func TestScannerWordLoopBoundaries(t *testing.T) {
	for offset := scannerScalarRun - 1; offset <= scannerScalarRun+wordBytes+1; offset++ {
		t.Run(strconv.Itoa(offset), func(t *testing.T) {
			body := strings.Repeat("x", offset)
			padding := strings.Repeat(" ", wordBytes) + "SELECT"
			for _, tc := range []struct {
				text   string
				suffix string
				kind   Kind
				start  uint32
				tail   uint32
			}{
				{"--" + body, "\n" + padding, KindWhitespace, 0, 0},
				{"/*" + body + "*x*/", padding, KindWhitespace, 0, 0},
				{`"` + body + `""x"`, padding, KindIdentifier, 1, 1},
				{`'` + body + `\'x''y'`, padding, KindString, 0, 0},
				{`E'` + body + `\`, "", KindError, 0, 0},
			} {
				input := tc.text + tc.suffix
				s := New([]byte(input))
				want := Token{Start: tc.start, End: uint32(len(tc.text)) - tc.tail, Kind: tc.kind}
				if tok, ok := s.Next(); !ok || tok != want {
					t.Fatalf("%q: got %+v, want %+v", input, tok, want)
				}
				if tc.suffix == "" {
					continue
				}
				selectStart := uint32(len(input) - len("SELECT"))
				space := Token{Start: uint32(len(tc.text)), End: selectStart, Kind: KindWhitespace}
				if tok, ok := s.Next(); !ok || tok != space {
					t.Fatalf("%q: got %+v, want %+v", input, tok, space)
				}
				if tok, ok := s.Next(); !ok || tok.Kind != KindSelect || tok.Start != selectStart {
					t.Fatalf("%q: SELECT token = %+v, ok = %v", input, tok, ok)
				}
			}
		})
	}
}

func TestScannerDenseCommentDelimiters(t *testing.T) {
	block := "/*" + strings.Repeat("*x", 4*scannerScalarRun) + "*/"
	line := "-- x" + "\n"
	s := New([]byte(block + strings.Repeat(line, 4*scannerScalarRun)))
	if tok, ok := s.Next(); !ok || tok != (Token{Kind: KindWhitespace, End: uint32(len(block))}) {
		t.Fatalf("block token = %+v, ok = %v", tok, ok)
	}
	for i := range 4 * scannerScalarRun {
		start := uint32(len(block) + i*len(line))
		end := start + uint32(len(line)) - 1
		for _, want := range []Token{{Start: start, End: end, Kind: KindWhitespace}, {Start: end, End: end + 1, Kind: KindWhitespace}} {
			if tok, ok := s.Next(); !ok || tok != want {
				t.Fatalf("line %d: got %+v, want %+v", i, tok, want)
			}
		}
	}
}

func TestScannerGraphPatternCommentBoundaries(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  Kind
	}{
		{"MATCH (a) -- note\n-- (b) RETURN a", KindWhitespace},
		{"MATCH (a -- note\n)-->(b) RETURN a", KindDash},
		{"MATCH (a) /* note */ -->(b) RETURN a", KindDash},
		{"MATCH (a), (b)-->(c) RETURN c", KindDash},
		{"MATCH (a), p = (b)-->(c) RETURN c", KindDash},
		{"SELECT MATCH (a), f(x)--(note)", KindWhitespace},
	} {
		start := uint32(strings.LastIndex(tc.query, "--"))
		s := New([]byte(tc.query))
		for {
			tok, ok := s.Next()
			if !ok || tok.Start >= start {
				if !ok || tok.Start != start || tok.Kind != tc.want {
					t.Fatalf("%q: got %+v, want kind %v at %d", tc.query, tok, tc.want, start)
				}
				break
			}
		}
	}
}

func TestScannerLessThanHashPrefixes(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want []Token
	}{
		{"<#", []Token{{0, 1, KindLessThan}, {1, 2, KindError}}},
		{"<#x", []Token{{0, 1, KindLessThan}, {1, 2, KindError}}},
		{"<#-", []Token{{0, 1, KindLessThan}, {1, 3, KindJSONDelete}}},
		{"<#>", []Token{{0, 3, KindIPDist}}},
	} {
		s := New([]byte(tc.src))
		for _, want := range tc.want {
			if got, ok := s.Next(); !ok || got != want {
				t.Fatalf("%q: got %v, want %v", tc.src, got, want)
			}
		}
		if got, ok := s.Next(); ok {
			t.Fatalf("%q: unexpected trailing token %v", tc.src, got)
		}
	}
}

func TestScannerUnterminatedBlockCommentIsError(t *testing.T) {
	s := New([]byte("/* unterminated"))
	tok, ok := s.Next()
	if !ok || tok.Kind != KindError {
		t.Fatalf("token=%#v ok=%v", tok, ok)
	}
	if _, ok := s.Next(); ok {
		t.Fatal("scanner continued after unterminated comment")
	}
}

func TestScannerTokenizationDoesNotAllocate(t *testing.T) {
	src := []byte("SELECT id, value FROM counters WHERE value >= 1.5e-3")
	var s Scanner
	allocs := testing.AllocsPerRun(1000, func() {
		s.src = src
		s.pos = 0
		s.failed = false
		for {
			_, ok := s.Next()
			if !ok {
				break
			}
		}
	})
	if allocs != 0 {
		t.Fatalf("scanner tokenization allocations=%v, want 0", allocs)
	}
}

func TestScannerScanIntoSoAUsesCallerCapacity(t *testing.T) {
	src := []byte("SELECT id FROM t")
	var starts [16]uint32
	var ends [16]uint32
	var kinds [16]Kind
	stream := TokenStream{Starts: starts[:0], Ends: ends[:0], Kinds: kinds[:0]}
	s := New(src)
	count, ok := s.ScanInto(&stream)
	if !ok || count != len(stream.Kinds) || count == 0 {
		t.Fatalf("count=%d ok=%v stream=%#v", count, ok, stream)
	}
	if got := string(src[stream.Starts[0]:stream.Ends[0]]); got != "SELECT" {
		t.Fatalf("first token=%q", got)
	}
}
