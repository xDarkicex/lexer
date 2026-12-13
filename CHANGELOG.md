# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.17] — 2026-12-13

### Added

- Tokenize Cypher regular-expression equality (`=~`) as `KindCypherRegex`.
- Parse graph subqueries in SQL and native Cypher: correlated `EXISTS`, `COUNT`, read-only `CALL`, `UNION` inside graph blocks, relational MATCH bindings, and temporal snapshot clauses.
- Expose graph-subquery, snapshot, call, and native `CREATE`/`REMOVE`/map-`SET` metadata for mixed SQL/Cypher execution.

## [0.1.16] — 2026-12-12

### Added

- Parse native Cypher collection values: list literals, indexing and slicing, list comprehensions, map literals, and `UNWIND` pipeline stages.
- Add native pipeline write clauses (`SET`, `DELETE`, `DETACH DELETE`), projection source spans, and grouped MERGE/optional prefix metadata for execution.

## [0.1.15] — 2026-12-12

### Added

- Parse native `OPTIONAL MATCH`, grouped `EXPLAIN MATCH`, named paths and `shortestPath` after `WITH`, and grouped MERGE prefix `WHERE` predicates.
- Add Cypher star quantifier forms (`*`, `*n`, `*n..m`, `*..m`; bracketed `*` means one-or-more) and expose `ClauseOptional`, `PrefixClauseWheres`, and `CypherMinHops` for execution.

### Fixed

- Reject malformed or overflowing edge quantifiers instead of silently wrapping the hop count.

## [0.1.14] — 2026-12-12

### Added

- Preserve comma-separated paths and consecutive leading `MATCH` clauses in the Cypher AST, including multi-path prefixes before `MERGE`.
- Parse per-clause `MATCH ... WHERE` predicates and grouped `MATCH` after plain `WITH`; expose `MatchPattern.ClauseWheres`, `WithClause.MatchPattern`, and grouped `MERGE` `PrefixClauseEnds` for execution.

### Fixed

- Tokenize `<#-` as `KindLessThan` over `<` followed by `KindJSONDelete` over `#-`. The JSON-delete token now starts at the `#` byte.

## [0.1.3] — 2026-08-14

### Added

- Expanded SQL lexer/parser compatibility for LibraVDB, including JOIN MATCH paths, numeric literals, table constraints, foreign-key actions,
  `RETURNING`, upserts, set operations, window expressions, and parameterized aggregate arguments.
- Added parser coverage for the expanded SQL grammar and preserved the allocation-conscious SWAR lexer behavior.

## [0.1.2] — 2025-08-03

### Added

- SQL comment support: line comments (`-- ...` to end of line) and block comments (`/* ... */`).
  Comments are lexed as `KindWhitespace` so the parser skips them transparently.

## [0.1.1] — 2025-08-03

### Added

- **Aggregate tokens**: `KindCount`, `KindSum`, `KindAvg`, `KindMin`, `KindMax` with SWAR keyword matching.
- **DDL tokens**: `KindCreate`, `KindTable`, `KindIndex`, `KindDrop`, `KindAlter`, `KindAdd`, `KindGroup`, `KindHaving` with SWAR matching.
- **JOIN type tokens**: `KindLeft`, `KindRight`, `KindInner`, `KindOuter`, `KindFull`, `KindCross` with SWAR matching.
- **Constraint tokens**: `KindPrimary`, `KindKey`, `KindNull`, `KindUnique`, `KindDefault`, `KindConstraint`, `KindForeign`, `KindReferences`, `KindCheck` with SWAR matching.
- **Control flow tokens**: `KindIf`, `KindExists` with SWAR matching.
- **Parser/AST**:
  - `AggregateExpr` — `COUNT(*)`, `COUNT(col)`, `SUM(col)`, `AVG(col)`, `MIN(col)`, `MAX(col)` with `DISTINCT` modifier.
  - `SubqueryExpr` — parenthesized `SELECT` subqueries in expression context.
  - `CreateTableStmt`, `DropTableStmt`, `CreateIndexStmt`, `DropIndexStmt`, `AlterTableStmt` — full DDL parsing with `IF EXISTS`/`IF NOT EXISTS` support.
  - `ColumnDef.Flags` bitmask: `ColFlagNotNull`, `ColFlagPrimaryKey`, `ColFlagUnique`.
  - `parseColumnConstraints()` — `NOT NULL`, `PRIMARY KEY`, `UNIQUE`, `DEFAULT`, `CHECK`, `REFERENCES`, `CONSTRAINT name`.
  - `SelectStmt` extended: `GroupBy` (column references), `HavingExpr` (binary expression), `ORDER BY`, `LIMIT`.
  - `JoinClause.Type` enum: `JoinInner`, `JoinLeft`, `JoinRight`, `JoinFull`, `JoinCross` with `[LEFT|RIGHT|FULL] [OUTER] JOIN` parsing.
  - `Projection.Alias` — `SELECT expr AS alias` support.
- 29 new lexer tokens total, 692 insertions.

## [0.1.0] — 2025-08-02

### Added

- Initial release.
- SWAR-accelerated lexer (`lexer.go`) with full token kind set for LibraVDB's hybrid SQL, graph-pattern (PGQ), and vector-similarity (pgvector) query language.
- `caseInsensitiveMatch` — single-`uint64` branchless keyword resolution for keywords ≤ 8 bytes.
- Byte-scanning primitives (`swar.go`): `FindByte`, `FindByteNot`, `SkipWS`, `FindAnyByte6`, `FindAnyByte8` — all SWAR-accelerated, allocation-free.
- `TokenStream` SoA type for cache-optimal batch token storage.
- Unit tests and property-based tests (`testing/quick`) for all SWAR primitives.
- Benchmark suite with naive baselines.
- Dual licensing: Apache 2.0 + MIT.
