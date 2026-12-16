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
the daemon assignment handler for memory manager runs. The prompt is written in
Chinese; CLI commands, JSON field names, and enum values retain their original
identifiers. The injected prompt covers knowledge selection, scope, evidence
reading, memory mutations, and completion. Scheduling, workspace settings, and
page behavior are maintained by the service and UI described below.
The prompt states each selection and mutation rule once and groups CLI syntax
under a shared scope convention in the execution flow.
Extraction and refinement
share evidence, durability, distinct-value, and practical-benefit requirements.
The decision sequence is lasting value, semantic deduplication, then minimum
sufficient expression. Existing storage and brevity do not establish value.
Explicit requests to remember content establish intended value and scope;
general review requests authorize evaluation.
Retention requires positive evidence of a continuing preference, stable domain
fact, or verified method that avoids substantial rediscovery in independent
tasks. A source requirement's deliverable, implementation choices, and acceptance
criteria remain task-scoped. Imagining a similar task supplies no retention
evidence. Refinement decides eligibility before rewriting and deletes its target
when lasting value remains unsupported after available evidence is reviewed.

The writing rules assign retrieval cues to title/summary/keywords, knowledge to
content, additional business conditions to applicability, and necessary evidence
references to server-managed sources. `automaticMemorySources` derives references
from the authenticated review material; clients omit sources on writes. Edits
preserve prior references, and model-authored notes are discarded. Refine jobs
retrieve retained evidence through `sources --message` or `--task`, scoped to
existing memories. Normal task list/get responses and recall omit sources. Recalled text states knowledge directly. Remove text that contributes
nothing to meaning, applicability, or reproducibility. Limits are ceilings:
title 30 characters, summary 80, content 300, applicability 80, five keywords;
essential verified procedures may use 800 content characters.

Extraction adds independent knowledge or updates a covered topic by ID and key.
Reusing knowledge alone requires only the completion receipt. Refinement reads
the requested entry, its sources, and related entries; it can delete or update
without new conversation evidence. Delete when no unique useful knowledge
remains, update retained knowledge that needs correction or compression, and
keep unchanged only when it meets all quality requirements. Preserve useful
unique content under partial overlap. Changes stay within the request's scope.
Automatic reviews preserve human-curated entries and deleted topics.

Refine memory on a card queues a manual request with the entry ID. The manager
verifies mutations before finishing and reports the outcome with a concise
reason. Updated and unchanged retention identify supporting evidence of lasting
value and an independent future use. Review history
shows before and after content for updated entries.

Workspace memory settings and clearing: Work → Memories. Automatic extraction defaults to enabled; disabling it preserves recall and manual updates. Clearing shared memories and all project memories requires two UI confirmations and removes entries and revision history.

Project list previews: `ListProjects` batches `GetProjectMemoryPreviews` and returns `memory_preview`. The shared `ProjectMemorySection` links from the list or project sidebar to `/{workspace}/projects/{id}/memories`; `ProjectMemoryPage` and `MemoryCard` render complete content and inline editing. Derived edit metadata is maintained by `memoryDraftWrite`.

Workspace shared memory: `/api/workspaces/{id}/shared-memories`; CLI `multica memory <operation> <workspace-id> --workspace`. Workspace jobs use the same sources/finish API under this path. The memory service combines both scopes into a bounded snapshot, including workspace and project revision numbers; project keys override matching shared keys. Shared entries use a NULL project_id and a workspace-scoped unique key. Work → Memories opens `/{workspace}/memories` for all scopes; `?scope=global` selects workspace memories and `/{workspace}/projects/{id}/memories` selects project memories. The page uses the scope list/count endpoints, full-content cards, inline editing, and the Add memory request form. Automatic extraction and two-confirmation clearing are managed here. Workspace clearing removes both scopes and advances their revisions.

Automatic extraction: `IdleMemoryScanJob` calls `ScanIdleMemories` every 10 minutes. Each Issue or chat becomes eligible after 3 hours of inactivity by default; the Memories page allows changing the idle duration. Pending or running source tasks postpone extraction. The workspace runs one memory manager task at a time, with manual requests prioritized. `memory_interaction.sql` derives activity from persisted user messages, Issue content and terminal tasks, including Feishu chats. Project-associated interactions use project scope; unassigned interactions use shared scope. `prepareIdleMemoryJob` reads the next chronological batch after successful extraction progress, adds the previous summary and applies `SelectEvidence`: user input and final answers first, approximately 16,000 tokens total and 2,000 per tool output. Images/audio become placeholders and credentials are redacted. `sources --message <message-id>` retrieves bounded details. `finish --summary <text>` advances progress, including no-op reviews. Failed attempts reuse the prepared batch; three failed attempts expose manual retry. Deleted sources cancel reviews. Disabling automatic extraction or clearing memories establishes the starting point for future automatic work.

Direct additions: `MemoryRequestForm` uses `newMemoryWrite` to derive a title and bounded index fields from the full user content, then calls the existing project/shared memory save mutation. The server marks member writes as curated and active entries participate in recall immediately. The separate manager submission action creates a review request. Both actions preserve input on failure and disable the form while pending.

Automatic extraction starts with activity after activation. New workspaces use their creation time; existing workspaces use the time idle extraction is installed. Re-enabling extraction and clearing memories establish a new starting point.

Review display: `project_memory.sql` lists source titles (including source-task-backed historical jobs), run timestamps, final responses, and memory changes derived from task-attributed revisions. `project_memory.go` attributes successful mutations to the authenticated task; dispatch marks new runs as supporting structured results. `project-memory-page.tsx` combines scope reviews by execution time in one initially collapsed history panel, displays ten at a time with Show more, and keeps retry actions scoped to the original project. Reviews with zero mutations display a neutral no-change result. Review details open the transcript. `memory-queries.ts` refreshes on mount/focus, and `use-realtime-sync.ts` invalidates project/memory queries on task lifecycle events.
