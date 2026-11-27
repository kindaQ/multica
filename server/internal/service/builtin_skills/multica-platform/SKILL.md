---
name: multica-platform
description: "Use for Multica platform actions the runtime brief does not fully cover: issue and PR contracts, charts and files in comments, mentions, agents, squads, autopilots, projects, runtimes, skill import. Not for the product code you are working on."
user-invocable: false
allowed-tools: Bash(multica *), Bash(git *), Bash(gh *)
---

# Operating Multica

Use the configured agent workflow for result comments, progress notifications,
role handoffs, and completion status. Your runtime brief supplies task context
and commands. Workflow checks assess possible gaps and respect current user
decisions. This skill owns the platform contracts behind them — what a command actually does, what the server validates, and which writes
have consequences you cannot take back.

Read the invariants below, then open the reference(s) your task actually needs
— usually one, sometimes a few. Do not read them all.

## Routing

| Open | When the task is about |
|---|---|
| `references/issues.md` | Issues: workflow continuation checks and concise stop notifications, notification supplements and routing to the originating Feishu group topic, PR linking, reading a linked PR's state, custom properties, status side effects, sub-issues and stages, who else is running, wakeups (events, conditions, timers, check-ins), charts vs attached files in a comment |
| `references/mentions.md` | Writing a `mention://` link: which types enqueue a run, which are inert, why one silently did nothing |
| `references/agents.md` | Creating, copying or debugging an agent definition: fields, secrets, MCP config, skill binding |
| `references/squads.md` | Squads: leader routing, roster, automatic Feishu Bot sharing, recording leader activity, why a squad did or did not run |
| `references/autopilots.md` | Autopilots: schedule / webhook / manual triggers, `create_issue` vs `run_only`, why one did not fire |
| `references/projects.md` | Projects and their durable resources (`github_repo`, `local_directory`, worktree mode) |
| `references/runtimes.md` | Runtimes, daemons, `repo checkout`, and the task CLI boundary |
| `references/skill-import.md` | Importing a skill into this workspace from a URL or a local archive |

Open what the task needs. A single-domain task usually needs one; a task that
crosses domains needs each domain it touches — creating a squad, assigning it an
issue, then writing a mention needs `squads.md`, `issues.md` and `mentions.md`,
and skipping one of those means acting on a contract you have not read.

What is never right is reading all eight because you are not sure. Each
reference states its own contracts in full and none depends on another, so
pick by domain and skip the rest.

## Invariants

These hold across every reference and are not repeated there.

**Internal notes stay in the Issue.** A comment beginning with the `/note` command
does not trigger agents. Agent comments containing `mention://agent/` or
`mention://squad/` mention links remain available for internal handoffs.
Both kinds of comments, including their attachments, are excluded from automatic
Feishu forwarding and rejected by `--comment-id` notifications. Send user-facing
content as a separate ordinary reply or notification.

Automatic Issue replies and notifications sent with `--comment-id` include
the original comment’s linked attachments: supported images appear with the text, and files follow in the
same topic. Replies quoting any of these messages return to the original
comment by the quoted Feishu message ID, including when the notification was sent directly to a user. Attach files to the comment using `--attachment`; local paths in the
comment body do not upload files. Proactive rich-text notifications also save
their images as attachments on the generated Issue comment. The notification
succeeds after its images are saved. If saving fails, retry the original
rich-text request with the same key. For a failed comment supplement, retry
the same comment ID. Successful message parts are not sent again.

**Feishu guest access uses owner-approved pairing.** A guest receives a code after
contacting the bot. The bot owner runs `multica feishu pairing approve <code>`
on their client with a personal Multica login; the guest needs no Multica
account. Use `multica feishu pairing list` to inspect requests and approved users,
and `multica feishu pairing revoke <pairing-id>` to remove access. Codes expire
after one hour. Agents cannot approve pairing through task credentials.
Ordinary group messages and unrelated quotes do not request pairing. Shared
users continue tasks by replying to bot messages in their conversation or issue topic.
Direct messages require no mention. In group chats and group topics, explicitly @mention the Feishu bot. Multica routes the message to the appropriate agent. On an Issue, the mention supplies the comment. Quoted and recent group discussion accompanies the task as background. To share a file, upload it, then quote the file message and @mention the bot. The file becomes an attachment on that Chat message or Issue comment. A clarification in the Issue topic includes replies since the latest request for input.

**Read before you write.** Start with the read-only commands the reference you
opened names — most domains have a `list` and a `get` that take `--output json`
and have no side effects. Run those before any mutation. When a command's shape
is unclear, `multica <command> --help` beats guessing at flags.

**A name is not an id.** Mention links, assignment, and every `--*-id` flag take
a real UUID from the matching `list --output json`. Never type a display name
where an id belongs, and never invent a UUID: an id that is well-formed but
belongs to nothing fails in ways that read like a permission error, which sends
you debugging access when the real problem was the id.

**`--output json` writes to stdout; warnings and confirmations go to stderr.**
Do not merge them (`2>&1`) into anything that parses the output — that makes a
write which SUCCEEDED look like it failed, and invites a duplicate retry.

**Writes are real.** Creating, updating, deleting, assigning, commenting,
mentioning, triggering and status changes mutate durable workspace state or
start agent runs that cost real budget. Never run one to see what happens. When
the user has not asked for a specific mutation, propose it instead of making it.

**Status keys identify workflow states; categories describe lifecycle only.**
Custom statuses do not inherit built-in automation behavior. For status side
effects and API field meanings, read `references/issues.md`.

**Comment reads stay bounded.** Scan the threads cheaply
(`--roots-only --summary --compact`), then expand only what matters
(`--thread <thread-id> --tail 30`). Never one unbounded pull — a wide read on a
busy issue costs more than the answer is worth and still buries the reply
bodies where triggers and instructions actually live. One exception, and it is
narrower than it looks: when the per-turn message hands you a `--since` delta
read, that read is the bounded scan — the server already computed which
comments are new, so running it returns exactly those and nothing else.

## When behavior looks wrong

Classify before concluding: expected behavior, a configuration problem, a
product limitation, or an actual bug. Explain what the platform currently does
rather than defending it; when the behavior is technically correct but bad for
the user, say so and propose a scoped change.

Do not silently alter routing, briefing, or trigger behavior to make a complaint
go away. Those are product contracts, and changing one without confirmation
moves the surprise to somebody else.

Workspace administrators can disable automatic memory extraction or clear all project memories on the Memories page under Work. Automatic extraction defaults to enabled. Disabling it preserves existing recall and manual updates; clearing requires two confirmations and removes entries and revision history.

Project lists show memory content previews. Opening project memories navigates to the project’s dedicated memories page, with full entries and inline editing. Members edit title, content and activation; applicability and provenance are under additional details. Content edits refresh the index excerpt and title keywords. Existing provenance survives deletion of its original issue.

The Memories page shows global and project memories with scope navigation and counts. Add memory offers Add directly to save user content immediately, and Submit to Memory Manager to request consolidation. Direct additions are active, human-curated entries. Read shared entries using `multica memory list <workspace-id> --workspace`. The memory manager maintains both scopes; users manage shared memories from Work → Memories. See [project memory source map](references/project-memory-source-map.md).

Each memory card has Refine memory beside Edit memory. It requests a manual review of the same entry; Review history shows the result and before and after content when the entry changes.

Chats with no associated project, including web and Feishu chats, are reviewed for global memories after 3 hours of inactivity by default, checked every 10 minutes. Chats associated with a project use project memories. The Memory Manager retains qualifying reusable knowledge and updates existing topics; automatic extraction follows the workspace setting.

The Memories page provides one Review history control beside Add memory. History starts collapsed; opening it combines the selected scopes chronologically, with scope labels and ten reviews at a time. Show more reveals additional loaded reviews. Each review shows its source, execution time, and created/updated/deleted memory titles. Reviews with no changes say that no long-term memory was needed. Earlier reviews display their existing final response. Run details open the execution transcript. Retrying uses the original request and associated conversation. One Memory Manager link appears in the page header. Memory lists and counts refresh on run lifecycle events and when the page is reopened.

Memory provenance is managed by the server. Memory writes contain knowledge fields only; original message and task references are attached automatically and preserved on edits. Memory managers can inspect these references during refinement. Ordinary task recall and memory reads exclude sources.
