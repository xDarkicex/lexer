package lexer

import "testing"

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
		s := New([]byte(tc.src))
		for range 3 {
			s.Next()
		}
		for _, want := range tc.want {
			if got, ok := s.Next(); !ok || got != want {
				t.Fatalf("%q: got %v, want %v", tc.src, got, want)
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
