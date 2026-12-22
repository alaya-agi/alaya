# Phase 4 — Cognitive Runtime: Design Blueprint

**Status:** Implemented (2026-12-20); verification and the concurrent-init reliability fix are recorded in `TECHNICAL_DECISIONS.md` D24.
**Sources:** `docs/mvp-design.md` §8 (Task Initialization, Context Projection, Retrieval), §6.9 (Seed), §9.3 (Seed Evaluation), §15/§16, `docs/IMPLEMENTATION_PLAN.md` milestone 4 and **Phase 4 addendum** (§12), `docs/TECHNICAL_DECISIONS.md` D24.

**Governance revision note (D29, 2026-12-21):** Retrieval and context rules are
unchanged: only `active` Memories, `supported`/`validated` Knowledge (`validated`
only when `governance.require_knowledge_review` is true), and applicable `active`
Seeds are eligible; candidate, rejected, deprecated, retired and other inactive
objects are excluded from ordinary context. Governance may now create/advance
objects automatically under L0–L2 policy, but provisional objects are still not
treated as fully trusted, Seed activation remains separate from causal
contribution, and L3 objects are not effective before human authorization. See
[`GOVERNANCE_REVISION_REPORT.md`](GOVERNANCE_REVISION_REPORT.md).

## 1. Scope

Delivered in Phase 4:

1. Memory retrieval and Knowledge retrieval (exact ID / tag / metadata / status filters,
   SQLite FTS5 full-text candidate selection, deterministic rule-based relevance ranking,
   limits).
2. Context projection for a task (`CognitiveContext` with provenance, uncertainties,
   size limits).
3. Seed applicability filtering, Seed activation projection (`Relevance` vs `Activation`)
   and persistent activation recording in `seed_activations`.
4. CLI inspection: `memory search`, `knowledge search`, `context build`,
   `activation list`.
5. Migration `0004_cognitive_runtime.sql`: `seed_activations`, FTS5 virtual tables and
   their sync triggers.

Explicitly **not** in Phase 4: MCP server/tools (Phase 5), provider adapters (Phase 6),
learning/proposal-generation workflow (Phase 7), vector retrieval, Seed adoption
workflow changes, contribution/evaluation records, a hard-constraint store, `beliefs`.

Acceptance mapping (spec §18):

| Acceptance | Where satisfied |
|---|---|
| Relevant context can be retrieved for a new task | `Service.BuildContext` with `TaskDescription` + optional `WorkingContext`; searches memories/knowledge and activates applicable active Seeds |
| Context includes provenance | every `MemoryReference`/`KnowledgeReference`/`SeedActivation` carries its source IDs |
| Seed activation is distinguishable from Memory retrieval | activations are projected only in `seeds` and persisted independently in `seed_activations`; memory/knowledge search never writes activations |
| Irrelevant records are excluded | default statuses (memory `active`; knowledge `supported`/`validated`; seed `active`), applicability filtering, minimum relevance threshold (`0.25`) for context retrieval, per-type limits and global character budget |

## 2. Verified FTS5 facts (2026-12-20, bundled `modernc.org/sqlite`)

Probe run against the real driver (SQLite **3.54.1**, `PRAGMA compile_options` shows
`ENABLE_FTS5`):

- FTS5 virtual tables, `MATCH`, `bm25()` and `snippet()` work.
- `unicode61` tokenizer **cannot substring-match Chinese** (continuous CJK text is one
  token). `trigram` tokenizer matches English and CJK substrings of **≥ 3 runes**
  case-insensitively (`parser`/`Parser`, `数据库` match; `迁移`/`数` do not via `MATCH`).
  The same `trigram` table accelerates `LIKE '%迁移%'`, which returns the right rows.
- Decision: use FTS5 `trigram` for candidate selection. Query units with ≥ 3 runes use
  `MATCH`; shorter units (typical 2-rune CJK bigrams, short ASCII tokens) use
  `LIKE ... ESCAPE '\'` over the indexed columns. FTS5 is a rebuildable derived index;
  the base tables remain authoritative.

## 3. Domain additions (standard library only)

### 3.1 `internal/domain/activation`

Persisted Seed activation record (`seed_activations` row). It records that a Seed was
activated for a task/context; it is **not** a Seed field, counter or causal claim.

```go
type Activation struct {
    ID              string            `json:"id"`
    SeedID          string            `json:"seed_id"`
    TaskID          string            `json:"task_id"`
    AgentID         string            `json:"agent_id,omitempty"`
    SessionID       string            `json:"session_id,omitempty"`
    Relevance       float64           `json:"relevance"`
    Activation      float64           `json:"activation"`
    Rationale       string            `json:"rationale,omitempty"`
    TaskDescription string            `json:"task_description,omitempty"`
    Context         string            `json:"context,omitempty"`
    CreatedAt       time.Time         `json:"created_at"`
    Metadata        map[string]string `json:"metadata,omitempty"`
}
```

Invariants: `id`, `seed_id`, `task_id` and `created_at` required; `relevance` and
`activation` finite and in `[0,1]`; `Normalize` trims strings, UTC timestamps, copies
metadata. `TaskID` is stored verbatim without a foreign key: context may be requested
for a task that has not been ingested yet. `SeedID` is a foreign key to `seeds(id)`.

### 3.2 `internal/domain/cogcontext`

Projection types (package name avoids collision with the standard `context` package):

```go
type CognitiveContext struct {
    TaskID        string             `json:"task_id"`
    AgentID       string             `json:"agent_id,omitempty"`
    SessionID     string             `json:"session_id,omitempty"`
    Memories      []MemoryReference  `json:"memories,omitempty"`
    Knowledge     []KnowledgeReference `json:"knowledge,omitempty"`
    Seeds         []SeedActivation   `json:"seeds,omitempty"`
    Constraints   []string           `json:"constraints,omitempty"`
    Uncertainties []string           `json:"uncertainties,omitempty"`
    GeneratedAt   time.Time          `json:"generated_at"`
}

type MemoryReference struct {
    MemoryID            string   `json:"memory_id"`
    MemoryType          string   `json:"memory_type"`
    Summary             string   `json:"summary,omitempty"`
    Content             string   `json:"content"`
    Tags                []string `json:"tags,omitempty"`
    Relevance           float64  `json:"relevance"`
    SourceExperienceIDs []string `json:"source_experience_ids"`
    SourceEventIDs      []string `json:"source_event_ids,omitempty"`
}

type KnowledgeReference struct {
    KnowledgeID     string   `json:"knowledge_id"`
    Title           string   `json:"title"`
    Claim           string   `json:"claim"`
    Confidence      float64  `json:"confidence"`
    Status          string   `json:"status"`
    Relevance       float64  `json:"relevance"`
    EvidenceRefs    []string `json:"evidence_refs"`
    SourceMemoryIDs []string `json:"source_memory_ids,omitempty"`
}

type SeedActivation struct {
    SeedID              string   `json:"seed_id"`
    Name                string   `json:"name,omitempty"`
    Disposition         string   `json:"disposition,omitempty"`
    Relevance           float64  `json:"relevance"`
    Activation          float64  `json:"activation"`
    Rationale           string   `json:"rationale,omitempty"`
    ActivationID        string   `json:"activation_id,omitempty"`
    SourceExperienceIDs []string `json:"source_experience_ids,omitempty"`
    SourceKnowledgeIDs  []string `json:"source_knowledge_ids,omitempty"`
}
```

The extra optional fields (`name`, `disposition`, provenance IDs, `activation_id`)
extend the spec sketch while keeping `seed_id`/`relevance`/`activation`/`rationale`
intact; every projected item preserves its source reference.

`Validate`: non-empty `task_id`, non-zero `generated_at`, each item has its ID, scores
in `[0,1]`, memories carry `source_experience_ids`, knowledge carries `evidence_refs`,
seeds carry `seed_id`; duplicate item IDs within a section are rejected. `Normalize`
trims strings, UTC timestamp.

## 4. Text processing and matching (application layer)

`queryUnits(text)` produces deterministic search units (deduped, first-seen order):

- Lowercase.
- Contiguous **Han** runs: emit overlapping 2-rune bigrams (`数据库迁移` →
  `数据`, `据库`, `库迁`, `迁移`); a single rune run emits itself.
- Contiguous **letter/digit** runs (non-Han): emit the lowercase run as one unit
  (`JSON parser v2` → `json`, `parser`, `v2`).
- Everything else (whitespace, punctuation, symbols) separates runs.
- No stemming, stop-word list or synonym expansion.

A unit **matches** an entity when it is a case-insensitive substring of the entity's
searchable text. Storage realizes this with FTS5 `trigram` (`MATCH` for units with
≥ 3 runes, quoted and quote-escaped) and `LIKE '%unit%' ESCAPE '\'` for shorter units.

Searchable text:

- Memory: `content`, `summary`, `tags` (joined by space).
- Knowledge: `title`, `claim`, `explanation`, `context`, `limitations`.
- Seed scoring: `name`, `description`, `disposition`, `applicability`,
  `expected_effect`.

## 5. Retrieval services (`internal/application/cognitive`)

### 5.1 Memory search

```go
type MemorySearchFilter struct {
    Query    string
    IDs      []string
    Tags     []string
    Statuses []memory.Status
    Metadata map[string]string
    Limit    int // default 10, max 100
}
type MemoryHit struct {
    Memory    memory.Memory `json:"memory"`
    Relevance float64       `json:"relevance"`
}
func (s *Service) SearchMemories(ctx, filter MemorySearchFilter) ([]MemoryHit, error)
```

- Requires at least one of `Query` (with ≥ 1 query unit), `IDs` or `Tags`.
- Default `Statuses`: `active` only. Explicit statuses must be valid and are honored
  (e.g. include `archived`); invalid values rejected.
- Matching: candidate set = `Query` units **all** match (AND; a query with multiple
  units narrows). `IDs` restricts to the listed IDs; `Tags` keeps memories containing
  **all** listed tags (exact, case-sensitive tag values); `Metadata` keeps memories
  whose metadata contains every key with the exact value. Status filter applies in SQL;
  tag/metadata filters apply after decoding.
- Relevance (`round4`):
  - ID filter match → `1.0`.
  - Otherwise if query has units: `coverage = matchedUnits/len(units)` (unit appears in
    memory searchable text), `phrase = 0.2` when the trimmed lowercase full query is a
    substring of `content` or `summary`, `relevance = min(1, 0.8*coverage + phrase)`.
  - Otherwise (tag-only retrieval): `0.8`.
- Order: relevance DESC, `created_at` DESC, `id` ASC; then apply `Limit`.
- Provenance (`source_experience_ids`, `source_event_ids`) is loaded for returned hits.

### 5.2 Knowledge search

```go
type KnowledgeSearchFilter struct {
    Query    string
    IDs      []string
    Statuses []knowledge.Status
    Metadata map[string]string
    Limit    int
}
type KnowledgeHit struct {
    Knowledge knowledge.Knowledge `json:"knowledge"`
    Relevance float64             `json:"relevance"`
}
func (s *Service) SearchKnowledge(ctx, filter KnowledgeSearchFilter) ([]KnowledgeHit, error)
```

- Requires `Query` (with units) or `IDs`.
- Default `Statuses`: `supported`, `validated` (candidate/rejected/deprecated are
  excluded unless explicitly requested).
- Same AND-unit matching, metadata filter, scoring (`content`/`summary` replaced by any
  knowledge searchable field for the phrase bonus), ordering and limit.
- Provenance (`source_memory_ids`) is loaded for returned hits.

### 5.3 Context request and limits

```go
type ContextRequest struct {
    TaskID          string
    TaskDescription string
    WorkingContext  string
    AgentID         string
    SessionID       string
    MemoryLimit     int // default 5, max 50
    KnowledgeLimit  int // default 5, max 50
    SeedLimit       int // default 3, max 50
    MaxChars        int // default 4000, max 100000
}
func (s *Service) BuildContext(ctx, req ContextRequest) (cogcontext.CognitiveContext, error)
```

- `TaskID` and `TaskDescription` required; `WorkingContext` optional. Combined match
  text = `TaskDescription + "\n" + WorkingContext`; it must yield ≥ 1 query unit.
- Zero/negative limit fields take defaults; larger values clamp to maxima (documented
  behavior, like existing list limits).

### 5.4 Context construction flow

1. **Memories:** candidate memories = active, matching **any** description/context unit
   (OR to allow natural-language descriptions), then scored with the memory formula and
   kept only when `relevance >= 0.25`; top `MemoryLimit`.
2. **Knowledge:** candidate knowledge = `supported`/`validated`, matching **any** unit,
   scored with the knowledge formula, kept when `relevance >= 0.25`; top
   `KnowledgeLimit`.
3. **Seeds:** load all active Seeds (`status = active`; `Store.ListActiveSeeds` has no
   list limit, so very large Seed sets are never silently truncated; candidates/validated
   are never activated in Phase 4). For each Seed:
   - `applicabilityTerms` = whitespace/punctuation-split lowercase terms of
     `seed.Applicability`, deduped.
   - No applicability terms → applicable, `fit = 0.5` (broad applicability).
   - Otherwise applicable only when at least one term is a substring of the combined
     match text; `fit = 0.5 + 0.5 * matchedTerms/len(terms)`; non-applicable Seeds are
     excluded.
   - `overlap = coveredUnits/len(units)` where units from `queryUnits(match text)` are
     substring-checked against the Seed searchable text.
   - `relevance = round4(0.6*fit + 0.4*overlap)`.
   - `activation = round4(relevance * (0.4*strength + 0.3*confidence + 0.3*maturity))`.
     Activation and relevance stay distinct: relevance measures contextual fit,
     activation additionally gates by the Seed's strength/confidence/maturity. Seeds
     with `activation <= 0` are excluded.
   - Rationale is deterministic and contains the matched applicability count, text
     overlap and the three Seed scores (e.g. `applicability matched 1/2 terms; text
     overlap 0.38; seed scores strength=0.70 confidence=0.60 maturity=0.50`).
   - Order: activation DESC, relevance DESC, `created_at` DESC, `id` ASC; top
     `SeedLimit`.
4. **Character budget (`MaxChars`):** applied across the final projected items in
   section order Memories → Knowledge → Seeds, each in rank order. Item text length =
   rune count of projected text fields:
   - Memory: `content` + `summary`
   - Knowledge: `title` + `claim`
   - Seed: `name` + `disposition` + `rationale`
   Include an item only if `used + itemLen <= MaxChars`, otherwise skip it and
   continue with the next item; skipped items are counted.
5. **Activation recording:** after budget trimming, the projection is built, normalized
   and validated first; only then is every included Seed activation persisted in one
   `Store.Transaction` via `Tx.RecordActivation`, and the returned projection carries
   `activation_id`. A validation failure therefore writes no activation rows. Seeds
   themselves are never modified (no counters, no status/score changes). Memory/Knowledge
   retrieval writes nothing.
6. **Uncertainties** (deterministic order, deduped):
   - if any Seed is projected: `seed activation is contextual and does not establish
     causal contribution`;
   - for each projected Seed with `maturity < 0.5`:
     `seed <id> has low maturity (<maturity %.2f>)`;
   - for each projected Knowledge whose status is not `validated`:
     `knowledge <id> is <status>, not validated`;
   - if budget skipping dropped ≥ 1 item: `context size limit omitted <n> candidate
     item(s)`.
7. **Constraints:** empty in Phase 4; no authoritative constraint store exists yet.
   Seed activation never overrides hard constraints by construction (it only adds
   contextual suggestions).
8. **GeneratedAt:** single UTC timestamp for the whole projection. Structured log line
   `context built` records task ID, section counts and omitted count only (no payload
   text).

### 5.5 Activation listing

```go
type ActivationFilter struct {
    SeedID string
    TaskID string
    Limit  int // default 50, max 1000
}
func (s *Service) ListActivations(ctx, filter ActivationFilter) ([]activation.Activation, error)
```

Ordered `created_at` DESC, `id` DESC. Filters are exact matches, invalid empty values
ignored. `Service` keeps the same sentinel errors (`ErrNotFound` etc.).

## 6. Persistence ports and SQLite adapter

`cognitive.Store` additionally provides:

```go
FindMemories(ctx, MemoryRetrieval) ([]memory.Memory, error)
FindKnowledge(ctx, KnowledgeRetrieval) ([]knowledge.Knowledge, error)
ListActiveSeeds(ctx) ([]seed.Seed, error)
ListActivations(ctx, ActivationFilter) ([]activation.Activation, error)
```

with

```go
type MemoryRetrieval struct {
    Units    []string
    MatchAll bool
    IDs      []string
    Statuses []string
}
type KnowledgeRetrieval struct {
    Units    []string
    MatchAll bool
    IDs      []string
    Statuses []string
}
```

`cognitive.Tx` additionally provides `RecordActivation(ctx, activation.Activation) error`.
`sqlite.CognitiveStore` implements them:

- SQL builds parameterized conditions: `ids IN (...)`, `status IN (...)`, one condition
  per query unit (`id IN (SELECT <entity>_id FROM <entity>_fts WHERE <entity>_fts MATCH ?)`
  for units with ≥ 3 runes, otherwise `LIKE ? ESCAPE '\'` over the searchable columns),
  joined with `AND` (`MatchAll`) or `OR`, plus `ORDER BY created_at DESC, id ASC`.
- Rows are decoded with the existing scanners; provenance is loaded for every hit using
  the existing join-table queries.
- `RecordActivation` relies on service-side validation (the service validates via
  `activation.Validate` before calling); the SQLite insert enforces FK (`seed_id` →
  `seeds`) and CHECK constraints.
- `ListActiveSeeds` returns every `status = 'active'` Seed with no `LIMIT` (used by
  context projection); ordinary `ListSeeds` keeps its default-50 / max-1000 cap.
- `ListActivations` filters `seed_id = ?` / `task_id = ?`, orders `created_at DESC,
  id DESC`, `LIMIT ?` (default 50 / max 1000).

## 7. Migration `0004_cognitive_runtime.sql`

`0001`–`0003` stay immutable.

```sql
CREATE TABLE seed_activations (
    id               TEXT PRIMARY KEY,
    seed_id          TEXT NOT NULL REFERENCES seeds(id) ON DELETE RESTRICT,
    task_id          TEXT NOT NULL,
    agent_id         TEXT NOT NULL DEFAULT '',
    session_id       TEXT NOT NULL DEFAULT '',
    relevance        REAL NOT NULL CHECK (relevance >= 0.0 AND relevance <= 1.0),
    activation       REAL NOT NULL CHECK (activation >= 0.0 AND activation <= 1.0),
    rationale        TEXT NOT NULL DEFAULT '',
    task_description TEXT NOT NULL DEFAULT '',
    context          TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    metadata         TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_seed_activations_seed_created ON seed_activations (seed_id, created_at DESC);
CREATE INDEX idx_seed_activations_task_created ON seed_activations (task_id, created_at DESC);
CREATE INDEX idx_seed_activations_created ON seed_activations (created_at DESC);
```

FTS5 derived tables and sync triggers (trigram tokenizer, verified above):

```sql
CREATE VIRTUAL TABLE memory_fts USING fts5(
    memory_id UNINDEXED, content, summary, tags, tokenize = 'trigram'
);
CREATE VIRTUAL TABLE knowledge_fts USING fts5(
    knowledge_id UNINDEXED, title, claim, explanation, context, limitations,
    tokenize = 'trigram'
);
```

- `AFTER INSERT` / `AFTER UPDATE` / `AFTER DELETE` triggers on `memories` and
  `knowledge` keep the FTS rows in sync (update = delete old id + insert new row).
- The migration backfills existing rows with `INSERT INTO memory_fts ... SELECT ...`
  and `INSERT INTO knowledge_fts ... SELECT ...`.
- FTS tables are rebuildable derived data (not part of the authoritative model);
  backup/restore and read-only verification see them as ordinary schema objects.
- The migration runner executes each file as one transaction; probes confirmed the
  driver accepts multi-statement SQL including trigger bodies.

## 8. CLI (`internal/cli`)

All new commands reuse `withCognitiveRuntime` (initialized DB, no pending migrations),
`--json` and the existing table/time helpers.

| Command | Flags |
|---|---|
| `alaya memory search` | `--query TEXT`, `--id ID` (repeatable), `--tag TAG` (repeatable), `--status STATUS` (repeatable), `--meta key=value` (repeatable), `--limit N` (default 10), `--json` |
| `alaya knowledge search` | `--query TEXT`, `--id ID`, `--status STATUS`, `--meta key=value`, `--limit N`, `--json` |
| `alaya context build` | `--task ID` (optional; omit to generate a UUIDv4), `--description TEXT` (required), `--context TEXT`, `--agent ID`, `--session ID`, `--memory-limit N`, `--knowledge-limit N`, `--seed-limit N`, `--max-chars N`, `--json` |
| `alaya activation list` | `--seed ID`, `--task ID`, `--limit N` (default 50), `--json` |

- `memory search` / `knowledge search` text output: aligned table with relevance, ID,
  type/status, summary/title/claim, plus provenance summary (`SOURCE_EXPERIENCES`,
  `SOURCE_EVENTS` / `EVIDENCE`, `SOURCE_MEMORIES`).
- `context build` text output: task header, each section in order with relevance /
  activation / rationale / provenance / activation ID, then uncertainties and
  constraints (`(none)` when empty).
- Empty results print `No memories found.` / `No knowledge found.` /
  `No seed activations found.`; context with no hits prints the header, empty sections
  and generated time.

## 9. Test matrix

- **Domain unit tests:** `activation.Activation` normalization/validation (required
  fields, score bounds, NaN/Inf, `Normalize` copies metadata into a fresh map);
  `cogcontext.CognitiveContext`
  validation/normalization (required task/time, duplicate IDs, provenance requirements,
  score bounds), JSON round-trip with `omitempty`.
- **SQLite migration test `0004`:** upgrade `0002` → current applies `0003` and `0004`
  preserving data/checksums; FTS tables, triggers and backfill work; trigger
  insert/update/delete keeps `memory_fts`/`knowledge_fts` in sync; `seed_activations`
  CHECK/FK constraints enforced (invalid score, unknown seed, valid row).
- **Retrieval integration tests (real SQLite):**
  - Memory: exact ID, tag-only, text (English via FTS `MATCH`, 2-rune Chinese via LIKE,
    3-rune Chinese via FTS, multi-unit AND narrowing), status default (archived
    excluded, explicit status included), metadata filter, ranking order and tie-breaks,
    limit, provenance loaded, empty-criteria error, no activations written.
  - Knowledge: same categories, default statuses (`supported`/`validated` only;
    explicit candidate), exact ID, phrase bonus, provenance loaded.
  - `queryUnits` unit tests: English, punctuation, Chinese bigrams, mixed CJK/ASCII,
    single Han rune, dedupe/order.
  - Tie-breaks asserted directly on real SQLite (`TestRetrievalTieBreaksByID`):
    equal relevance and equal `created_at` order Memories/Knowledge by ID ASC, and
    Seeds with equal activation/relevance/`created_at` order by ID ASC;
    `ListActiveSeeds` returns all active Seeds past the default list cap (55 active +
    1 candidate, `TestListActiveSeedsHasNoLimit`).
- **Context integration tests:**
  - Retrieves relevant active memories/knowledge and applicable active Seeds for a new
    task (task row need not exist); excludes archived/superseded/candidate/rejected
    knowledge, inactive/candidate Seeds, non-applicable Seeds and low-relevance noise.
  - Provenance present on every projected item; uncertainties follow the documented
    rules; constraints empty.
  - Seed: unconditional applicability vs matched applicability terms vs no match;
    relevance/activation formula, rationale content, ordering, `activation <= 0`
    excluded, activation rows recorded with matching seed/task/scores/description and
    returned `activation_id`; Seeds table unchanged; repeated builds append new
    activations (no counters on Seeds).
  - Budget: per-type limits and `MaxChars` skip oversized items deterministically,
    omitted-count uncertainty recorded, later smaller items still considered.
  - Validation: missing task/description, description with no searchable units, limit
    defaults/clamps.
- **Activation tests:** `ListActivations` filters (`seed`, `task`), ordering and limit;
  memory/knowledge search does not create activation rows.
- **CLI integration tests (`t.TempDir()` sandbox):** seed memories/knowledge/seeds via
  the cognitive service, then exercise `memory search`, `knowledge search`,
  `context build` and `activation list` in text and `--json` modes, empty results,
  invalid filters, uninitialized DB / pending migration errors (pending file
  `0005_pending.sql`).

## 10. Deferred / limitations

- MCP tools (`alaya_get_context`, `alaya_search_memory`, `alaya_search_knowledge`,
  `alaya_list_seeds`) arrive in Phase 5; CLI handlers stay thin around the shared
  `cognitive.Service`.
- `Constraints` stays empty until an authoritative constraints source exists.
- No hard-field weighting or stemming; `LIKE` fallback for 1–2 rune units is linear in
  the table (acceptable for local MVP scale). FTS5 trigram index is larger than
  unicode61; accepted for correct CJK substring search.
- Activation recording happens on every `BuildContext` (no dedup): repeated calls append
  rows, preserving "activation is not confirmation" and enabling later evaluation.
- Seed activation/contribution evaluation, Task A → Task B learning workflow, Seed
  adoption changes and `beliefs` remain in later phases.
