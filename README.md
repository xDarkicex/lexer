# Lexer

A high-performance, SWAR-accelerated lexer for the [LibraVDB](https://github.com/xDarkicex/libraVDB) query language — the same token engine that powers LibraVDB's SQL, graph-pattern, and vector-similarity query surface. Freely distributed for the community to build tools against the LibraVDB query language.

Provided by **LibraVDB INC.**

---

## Example

The lexer accepts queries that blend SQL semantics, PGQ graph patterns, and pgvector-style vector operators:

```sql
SELECT id, embedding
FROM graph_table
MATCH (a)-[e]->(b)
WHERE SIMILARITY(embedding, [0.1, 0.5, 0.9]) > 0.8
ORDER BY SIMILARITY(embedding, [0.1, 0.5, 0.9]) DESC
LIMIT 100
```

---

## Performance

### Keyword matching and byte scanning

**1. Keyword matching — `caseInsensitiveMatch`**

The scanner compares the source bytes directly against lowercase ASCII keywords, without copying either operand.

**2. Byte scanning — `swar.go`**

Long comment and quoted-identifier runs use `FindByte`. String literals use a two-byte search for quotes and escapes, and horizontal whitespace uses `SkipWS`. The scanner starts with scalar reads so short tokens avoid the word-loop setup.

The word loops process 8 bytes per iteration:

```go
replicatedB := uint64(b) * 0x0101010101010101
xored        := w ^ replicatedB
mask         := (xored - 0x0101010101010101) & ^xored & 0x8080808080808080
```

When `mask` is nonzero, `bits.TrailingZeros64(mask)>>3` yields the index of the first match. `FindByteNot` and `SkipWS` use aligned word loads and make matching bytes zero before locating the first differing byte. Scalar loops handle the unaligned prefix and the final partial word.

**Benchmark results** (64 KiB input):

| Operation | Naive | SWAR |
|---|---|---|
| `FindByte` | ~6.5 GB/s | ~14 GB/s |
| `SkipWS` | ~5.2 GB/s | ~18 GB/s |
| `FindAnyByte6` | ~3.1 GB/s | ~12 GB/s |

---

## API

### Scanner

```go
import "github.com/xDarkicex/lexer"

scanner := lexer.New([]byte("SELECT * FROM users WHERE age > 21"))
for {
    tok, ok := scanner.Next()
    if !ok || tok.Kind == lexer.KindEOF {
        break
    }
    // tok.Start, tok.End are byte offsets into the original input
    // tok.Kind is a Kind enum value
}
```

The scanner references the source until it is reset or becomes unreachable. The scanner emits `KindError` for sources longer than 2³²−1 bytes, and `parser.Parse` returns an error. The parser also limits combined SELECT and expression nesting to 1,024 frames.

In graph patterns, `--` and `-->` between parenthesized vertices are anonymous Cypher edges. In SQL expressions, `--` starts a line comment, including when the comment text begins with `(`.

After a complete graph vertex, a `--` token recognized as a line comment ends edge recognition, even across a newline. A block comment preserves the graph pattern, as in `MATCH (a) /* note */ --> (b) RETURN b`. In graph context, `MATCH (a) -- (b) RETURN b` denotes an undirected edge.

A native `MATCH` can supply comma-separated paths, including named paths such as `MATCH (a), p = (b)-->(c) RETURN p`. Grouped `MATCH` and `OPTIONAL MATCH` can start a query or follow `WITH`. The parser represents them as `NodeKindMatchPattern`, with ordered path references, clause boundaries, per-clause `WHERE` predicates, and optional-clause flags. Each path preserves its name and `shortestPath()` marker. A grouped prefix before `MERGE` records the same mandatory clause boundaries and predicates on the merge statement.

### Token

```go
type Token struct {
    Start uint32  // inclusive byte offset
    End   uint32  // exclusive byte offset
    Kind  Kind
}
```

Access the matched text via `input[tok.Start:tok.End]`.

### TokenStream (SoA)

```go
type TokenStream struct {
    Starts []uint32
    Ends   []uint32
    Kinds  []Kind
}
```

Use `(*Scanner).ScanInto(&stream)` to fill a caller-owned `TokenStream` with
preallocated capacity. Each call resets the slice lengths and reuses their
backing arrays. It returns the number written and a success flag. An error
token or insufficient capacity makes the flag false. Use `Scanner.Next`
when you need to process tokens as they arrive.

### SWAR Primitives

The byte-scanning functions in `swar.go` cap the supplied end offset at the source length. Their `uint32` offsets can address the first 2³²−1 bytes of an input.
`FindByteNot` is a public primitive for skipping a run of one byte value. It
returns the first different byte's index or the clamped end.

```go
pos := lexer.FindByte(src, 0, uint32(len(src)), '\n')
pos = lexer.FindByteNot(src, 0, uint32(len(src)), ' ')
pos = lexer.SkipWS(src, pos, uint32(len(src)))
pos = lexer.FindAnyByte6(src, start, end, [6]byte{',', '(', ')', '[', ']', '*'})
pos = lexer.FindAnyByte8(src, start, end, [8]byte{'"', '\'', '(', ')', '[', ']', '{', '}'})
```

---

## Token Kind Reference

| Kind | Lexeme(s) |
|---|---|
| `KindEOF` | — |
| `KindError` | unrecognized char |
| `KindWhitespace` | `' '` `'\t'` `'\n'` `'\r'` |
| `KindIdentifier` | `[a-zA-Z_][a-zA-Z0-9_]*` |
| `KindString` | `'…'` |
| `KindNumber` | `[0-9]+(\.[0-9]+)?` |
| **Delimiters** | `,` `(` `)` `[` `]` `{` `}` `.` |
| **Operators** | `+` `-` `*` `=` `>` `<` |
| **Arrows** | `->` `<-` `<->` `<#>` `<=>` |
| **SQL keywords** | `SELECT`, `FROM`, `WHERE`, `AND`, `OR`, `INSERT`, `UPDATE`, `DELETE`, `SET`, `VALUES`, `INTO`, `JOIN`, `ON`, `BETWEEN`, `IN`, `NOT`, `ORDER BY`, `DESC`, `LIMIT`, `AS` |
| **Graph keywords** | `MATCH`, `graph_table`, `vertex`, `edge` |
| **Vector keywords** | `vector_distance`, `similarity` |

---

## Project Structure

```
lexer.go          — Scanner, Token, TokenStream, Kind constants, keyword SWAR
swar.go           — FindByte, SkipWS, FindAnyByte6, FindAnyByte8 (exported)
swar_test.go      — unit + property-based tests (testing/quick)
swar_bench_test.go — benchmarks vs naive baselines
lexer_test.go     — integration tests for full query tokens
LICENSE           — MIT
LICENSE-APACHE    — Apache 2.0
```

---

## Tests

```sh
go test ./... -bench=. -benchmem
```

Property-based tests (`testing/quick`, 1000 iterations each) verify `FindByte`, `FindByteNot`, `SkipWS`, and `FindAnyByte6` against naive scalar implementations across randomized inputs.

---

## License

Dual-licensed under **Apache License 2.0** and **MIT**. See [`LICENSE`](LICENSE) and [`LICENSE-APACHE`](LICENSE-APACHE).

---

## Who's Using It

This is the official query language lexer for [**libraVDB**](https://github.com/xDarkicex/libraVDB) — built and maintained by **LibraVDB INC.** for the [LibraVDB Agentic Memory](https://libravdb.com) community.
