# Memory evidence and operations

| Evidence or operation | Authoritative interface |
| --- | --- |
| Current job request and source cutoff | `multica memory sources <project-id> <job-id>` |
| User corrections and final outcome | The returned `evidence` and `previous_summary` |
| Tool inputs and outputs | The bounded `evidence` batch; request details with `--message <message-id>` |
| Existing knowledge and deletion records | `multica memory list <project-id> --include-deleted --offset <offset>` |
| Full entry and current revision | `multica memory get <project-id> <memory-id>` |
| Accepted write | `multica memory save <project-id> --file <json-file> [--id <memory-id>]` |
| Deletion record | `multica memory delete <project-id> <memory-id> --revision <revision>` |
| Successful review receipt | `multica memory finish <project-id> <job-id> --summary "<continuation context>"` |

Messages may be incomplete or truncated; never describe missing evidence as
verified. Source IDs must identify material actually read. Describe business
triggers, prerequisites, and limitations so future tasks can decide whether a
lesson applies; applicability may be empty when no additional condition is needed.
`SaveProjectMemory` records workspace and project ownership in structured fields,
and memory queries filter by that scope. Ownership UUIDs belong in CLI arguments
and scope fields; omit them from title, summary, content, applicability, and
keywords. Identifiers essential to a verified business procedure remain part of
that procedure.

`service.MemoryInstructions` embeds the memory skill and is supplied through
the daemon assignment handler for memory manager runs. Its automatic selection
rules require evidence, durability, added knowledge, and concrete future benefit.
Concise and clear writing is its first principle. Each entry keeps one reusable
topic: title up to 30 characters, summary up to 80, content up to 300,
applicability up to 80, and up to five keywords. Essential verified commands or
parameterized SQL may extend content to 800 characters. Summaries serve as
search cues without repeating content; sources hold the investigation history.
Compare proposed knowledge with supplied instructions, skills, workflows, and
project documentation as well as the current entry returned by
`multica memory get`. General advice, routine execution bookkeeping, and existing
procedure restatements fail selection. Unsupported material is omitted; candidate
entries still require durable value and a concrete unresolved question. Explicit
requests to remember specific content establish intended value and scope.
Reusing an existing memory without a semantic change
requires only the completion receipt. Keep historical task and issue references
in structured sources; the recalled content contains the reusable rule or method.
For new knowledge about a covered topic, update the existing entry by ID and
revision. Only an independent new topic gets a new entry.
Refine memory on an existing card queues a manual request with the entry ID.
The manager reads that entry and its sources, then updates the same ID, deletes
it if it has no durable value, or finishes without changes. Review history
shows before and after content for updated entries.

Workspace memory settings and clearing: Work → Memories. Automatic extraction defaults to enabled; disabling it preserves recall and manual updates. Clearing shared memories and all project memories requires two UI confirmations and removes entries and revision history.

Project list previews: `ListProjects` batches `GetProjectMemoryPreviews` and returns `memory_preview`. The shared `ProjectMemorySection` links from the list or project sidebar to `/{workspace}/projects/{id}/memories`; `ProjectMemoryPage` and `MemoryCard` render complete content and inline editing. Derived edit metadata is maintained by `memoryDraftWrite`.

Workspace shared memory: `/api/workspaces/{id}/shared-memories`; CLI `multica memory <operation> <workspace-id> --workspace`. Workspace jobs use the same sources/finish API under this path. The memory service combines both scopes into a bounded snapshot, including workspace and project revision numbers; project keys override matching shared keys. Shared entries use a NULL project_id and a workspace-scoped unique key. Work → Memories opens `/{workspace}/memories` for all scopes; `?scope=global` selects workspace memories and `/{workspace}/projects/{id}/memories` selects project memories. The page uses the scope list/count endpoints, full-content cards, inline editing, and the Add memory request form. Automatic extraction and two-confirmation clearing are managed here. Workspace clearing removes both scopes and advances their revisions.

Automatic extraction: `IdleMemoryScanJob` calls `ScanIdleMemories` every 10 minutes. Each Issue or chat becomes eligible after 3 hours of inactivity by default; the Memories page allows changing the idle duration. Pending or running source tasks postpone extraction. The workspace runs one memory manager task at a time, with manual requests prioritized. `memory_interaction.sql` derives activity from persisted user messages, Issue content and terminal tasks, including Feishu chats. Project-associated interactions use project scope; unassigned interactions use shared scope. `prepareIdleMemoryJob` reads the next chronological batch after successful extraction progress, adds the previous summary and applies `SelectEvidence`: user input and final answers first, approximately 16,000 tokens total and 2,000 per tool output. Images/audio become placeholders and credentials are redacted. `sources --message <message-id>` retrieves bounded details. `finish --summary <text>` advances progress, including no-op reviews. Failed attempts reuse the prepared batch; three failed attempts expose manual retry. Deleted sources cancel reviews. Disabling automatic extraction or clearing memories establishes the starting point for future automatic work.

Direct additions: `MemoryRequestForm` uses `newMemoryWrite` to derive a title and bounded index fields from the full user content, then calls the existing project/shared memory save mutation. The server marks member writes as curated and active entries participate in recall immediately. The separate manager submission action creates a review request. Both actions preserve input on failure and disable the form while pending.

Automatic extraction starts with activity after activation. New workspaces use their creation time; existing workspaces use the time idle extraction is installed. Re-enabling extraction and clearing memories establish a new starting point.

Review display: `project_memory.sql` lists source titles (including source-task-backed historical jobs), run timestamps, final responses, and memory changes derived from task-attributed revisions. `project_memory.go` attributes successful mutations to the authenticated task; dispatch marks new runs as supporting structured results. `project-memory-page.tsx` combines scope reviews by execution time in one initially collapsed history panel, displays ten at a time with Show more, and keeps retry actions scoped to the original project. Review details open the transcript. `memory-queries.ts` refreshes on mount/focus, and `use-realtime-sync.ts` invalidates project/memory queries on task lifecycle events.
