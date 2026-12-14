# Project Memory — Hivemind (optional)

**Project memory is optional. Repository files are the final authority.** A
contributor without Hivemind access can read these rules and work normally.
No memory call is a precondition for reading or changing code, reviewing,
committing, opening a PR, or completing a GitHub Project operation. This applies
to every file in `.clinerules/`; all protocol steps below are conditional on
memory being available in this session.

## Configuration

- **MCP server:** `hivemind-ct` (Hivemind).
- **Project space:** `space_id="terraform-provider"` (exact spelling).

SHORT (notes), MID (consolidated bank), and LONG (semantic index) use this one
server and space. Tokens, endpoints, graph identifiers, and all other server
parameters belong in MCP client configuration, never in these rules. The LONG
binding is managed server-side and reported by `long_status`.

## Capability gate — resolve once per session

Start with memory **off**. Inspect the tools already exposed to the session;
this requires no server call. If no Hivemind tool is exposed, stop here and work
from repository files. Do not probe a different server.

If Hivemind exposes `space_info`, make exactly one capability probe:

```text
space_info(space_id="terraform-provider")
```

| Evidence | Session decision | Next action |
| --- | --- | --- |
| No Hivemind tool is exposed | Off | No probe; use repository files |
| Some Hivemind tools are exposed, but `space_info` is missing | Off | No probe; use repository files |
| The single probe succeeds and confirms access to the exact project space | On | Follow the conditional protocol below |
| Permission denied, or the credential does not carry the project space | Off | Use repository files |
| Missing-space response, partial listing, incomplete or ambiguous response | Off | Use repository files |
| Transport error, timeout, or any other outcome than confirmed success | Off | Use repository files |

There is no retry loop, second probe, or later capability probe in the same
session, including after context compaction or consolidation. Preserve the
decision across context changes; if it is lost, keep memory off for the rest of
the session. If a later required memory tool is missing or a memory call fails,
turn memory off for the rest of the session and continue from repository files.
Do not retry failed calls or automatically resubmit an ambiguous write.

An access refusal is never evidence that the space is absent. **Never create or
recreate a space, change its binding, bind to another space, fall back to a
personal namespace, or write notes anywhere else to satisfy this protocol.**
These actions could split the shared history or bypass the credential's access
boundary. This task protocol grants no space-creation or binding authority.

## Degraded mode — proceed silently

When memory is off, skip every memory operation, including notes, consolidation,
and LONG access. Continue the requested repository work normally. If a notice is
useful, emit only this line, verbatim, **at most once per session**:

```text
Note: project memory (hivemind / terraform-provider) is unavailable in this session — working from repository files.
```

Do not repeat it or ask the contributor to configure memory to continue. Memory
unavailability is session-local state: never include this notice, the capability
decision, or related infrastructure diagnostics in issues, PR bodies or comments,
commit messages, reviews, or the changelog. It does not leave a code or Project
operation incomplete.

## Responsibility separation

| Layer | Role | Authority |
| --- | --- | --- |
| Memory Bank (MID), fed by SHORT notes | Compact session bootstrap: current focus, open decisions, recent milestones | Mutable, agent-curated via notes |
| LONG | Durable semantic index, cross-document relations, historical/incident locator | Derived index, not authoritative content |
| Repository files | Canonical RFCs, incidents, runbooks, scripts, command transcripts, code | Final authority |

- **LONG complements the bank; it does not replace it.**
- **LONG localizes; canonical repository files confirm.**

The consolidator updates MID from SHORT according to the space rules. Do not ask
it to ingest documents into LONG or mirror LONG results into the bank. Ingestion
is a separate, explicitly authorized task driven by canonical repository files.
Entity classification / ontology is a server-side concern. These agent rules
must not declare any ontology, entity type, or classification rule.

## Session start — only when memory is on

Use the exposed Hivemind tools in this order:

1. `space_rules(space_id="terraform-provider")` — load the bank structure,
   sub-file index, and server-configured budgets.
2. `mid_read_all(space_id="terraform-provider")` — load all consolidated
   context in one call, including subdirectories.
3. `short_read(space_id="terraform-provider")` — read unconsolidated notes;
   use available filters or pagination to reach relevant contributions if the
   result is limited.
4. Identify the current focus and open decisions in `activeContext.md`, if the
   space rules define it, and confirm relevant facts in repository files.

Do not replace `mid_read_all` with individual startup reads. Use `mid_read` for
a specific file only when re-reading changed context is useful. After context
loss or a confirmed consolidation, reload only the context that changed, without
repeating the capability probe. Do not restart the protocol at every message.
Never assume a bank hierarchy: `space_rules` defines it.

## During work — SHORT notes

When memory is on and the tool is exposed, write atomic notes for new durable
facts, decisions, issues, completed milestones, or follow-up actions:

```text
short_note(space_id="terraform-provider", category="<category>", content="...")
```

| Category | Content |
| --- | --- |
| `observation` | Factual findings and relevant evidence |
| `decision` | Technical choices and their rationale |
| `progress` | Completed work and milestones |
| `issue` | Problems encountered and bugs |
| `todo` | Identified follow-up tasks |
| `insight` | Lessons and reusable patterns |
| `question` | Points to clarify and pending decisions |

One note carries one subject, its source, and its consequence. Do not duplicate
facts already captured in canonical repository files unless they change an
active plan; keep a short source pointer instead. Do not write polling chatter,
routine command logs, long query results, secrets, dumps, or client business
data. Use `short_search` for targeted note lookup when exposed.

Always address the project space on space-scoped calls. Use only tools and
arguments actually exposed by the client; do not invent missing capabilities.

## Bank hygiene and server-managed budgets

Follow the structure, size budgets, and retention guidance returned by
`space_rules`. Do not hardcode size thresholds or run a separate manual
compaction/archive loop: Hivemind manages compaction and archiving after a
successful consolidation, using the space configuration.

- Keep `activeContext.md`, when defined, to current focus, open decisions,
  active risks, next actions, and brief relevant pointers. Remove completed
  follow-up from the active context during consolidation.
- Keep `progress.md`, when defined, a bounded recent journal; route durable
  lessons to the appropriate sub-files rather than appending history forever.
- Prefer canonical repository documents for detailed incidents, RFCs, and
  runbooks. The bank retains concise pointers, not duplicated archives.
- Do not write directly to MID during normal work. Direct maintenance requires
  explicit user approval, suitable rights, and backups.

## Consolidation — explicit user validation only

At a significant milestone or session end, write a short summary note only if
there is new durable information. **Run consolidation only after explicit user
validation.** A request to “update memory bank” supplies that validation; routine
code work, a commit, or opening a PR does not. Do not make consolidation a gate
for completing the requested work.

When authorized, and only while memory is on, call once:

```text
mid_consolidate(space_id="terraform-provider")
```

Respect the native acknowledgement. `queued` or `running` confirms submission,
not completion. When it returns
`next_action="return_to_user_without_polling"`, return to the user immediately
without polling or launching follow-up memory calls. Do not submit a duplicate
job after an ambiguous acknowledgement or timeout.

`bank_consolidation_status` retains that exact name and is for an **explicit
manual check requested by the user**, using the returned job identifier and the
exposed schema. The optional monitoring tools `bank_consolidation_queues` and
`bank_stale_spaces` also retain their names; do not invent `mid_` replacements or
use them to bypass the no-polling acknowledgement. After the user confirms
completion, optionally re-read changed MID context. Consolidation grants no
authority for a separate LONG ingestion or binding change.

## LONG — locate, then confirm the canonical source

Only consider LONG while memory is on and the relevant tools are exposed.
Before any LONG query or authorized ingestion, read:

```text
long_status(space_id="terraform-provider")
```

An available runtime does not establish that this space is bound or indexed.
Use LONG only when the status confirms a connected binding and usable index for
this space. If status or query results are unbound, unavailable, incomplete,
stale, or inconclusive, use a targeted repository search. A failed call follows
the session-off rule above; do not repair or change bindings.

For historical or cross-document lookup, use the semantic locator when usable:

```text
long_query(space_id="terraform-provider", query="...")
```

Open the canonical repository file identified by the result's `source_path`
before deciding or changing code, documentation, infrastructure, or procedures.
If it cannot be opened, the query is not sufficient evidence for the decision.
Prefer the canonical file when it conflicts with the index. LONG is a derived
index: **it is never the authority for a rollback, an audit, or a recovery**.
Keep only short source pointers in notes, not verbatim LONG results.

Ingestion is a separate, explicitly authorized and scoped task, never a routine
session-end or post-consolidation side effect. Use only the ingestion tooling
actually exposed and supported by that client and credential; this protocol
does not prescribe ingestion tools. Start from stable canonical repository
documents with a stable `source_path` and exact revision; check existing content
before resubmitting to avoid duplicates. Never ingest the bank,
`activeContext.md`, or `progress.md` into LONG. Do not duplicate server-managed
automation with manual operations. Space creation and binding changes remain
outside this protocol's authority.
