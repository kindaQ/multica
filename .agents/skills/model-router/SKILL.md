---
name: model-router
description: "Use when a task would benefit from choosing a model by intent, or when delegating a one-off task to a specialized model. Teaches how to query available models, pick or create a dynamic agent, and dispatch the task with a runtime prompt."
allowed-tools: Bash(multica *)
---

# Model router

Pick the right model for a task and delegate it to a reusable dynamic agent.
The agent holds only a thin behavioral boundary; the real role and task arrive
at run time in the issue description.

## When to use

- A task clearly fits a capability that a different model handles better
  (code, data analysis, long-context reading).
- The user asks to delegate, fan out, or use a specific model for a subtask.

## Step 1: see what is available

```bash
multica models --output json
```

Each entry has `runtime_id`, `provider`, `models[]` (with `id`, `label`,
`default`) and `refreshing`. A `refreshing: true` runtime has no warm catalog
yet; its models will appear on a later call. Disabled and offline runtimes are
already excluded — this list is the real, usable inventory.

For one provider: `multica models --runtime codex --output json`.

## Step 2: pick a dynamic agent

```bash
multica dynamic-agent list --output json
```

Dynamic agents are named `agent:<capability>:<provider>:<model>`, are bound to
a runtime and model, and are reused across tasks. Prefer an existing agent
whose capability and model fit the task. Reuse is the default — do not create
a new agent just because a task is new.

Choose the model by task type using this mapping:

| Task type | Model |
|---|---|
| Docs and writing | hy4flash |
| Code, refactors, debugging | gpt-6.1-sol |

If a task does not fit these two types, pick the closest one. Find the
runtime_id that actually offers the chosen model from `multica models` output
and use it when creating the agent. Never invent a model id or runtime_id.
When two existing agents both fit, prefer the one already used successfully
for a similar task (`multica agent tasks <agent-id>`).

## Step 3: create a dynamic agent only when needed

Create an agent when no existing one matches the required capability or model:

```bash
multica dynamic-agent create <capability> \
  --runtime-id <runtime-id> \
  --model <model-id> \
  --provider <provider> \
  [--skill-ids <id1>,<id2>] \
  --output json
```

Use a short, stable capability token (`code`, `analysis`, `general`, `docs`).
Bind skills for durable capability (a code-review skill, a data skill); the
agent's instructions stay thin on purpose.

## Step 4: delegate with a runtime prompt

```bash
multica delegate \
  --dynamic-agent 'agent:code:codex:gpt-6.1-sol' \
  --prompt '<full task prompt>' \
  --title '<short title>' \
  --parent <current-issue-id> \
  --output json
```

Write `--prompt` as the complete task: role, goal, inputs, constraints and
expected output. This is the real instruction the runner sees; the agent's own
instructions only keep it in scope. Use `--prompt-file` for long prompts.

The command creates one issue with the prompt as its description and assigns
it to the dynamic agent. It does not create or archive agents. `--parent` makes
the delegated issue a child of the current one, so the platform wakes the
parent assignee when it closes — prefer this over blocking on `--wait`. When
woken, read the child's comments for the result. `--wait` is only for cases
that must collect the result within the same turn.

## Rules

- Never invent a model id or runtime id. Use only what `multica models` returns.
- Do not delegate a task you have not scoped. A vague prompt produces an
  unreliable result regardless of model.
- Keep accountability: review the delegated result before acting on it.
- If a delegated run fails, inspect `multica issue runs <issue-id>` and
  `multica issue run-messages <run-id> --issue <issue-id>` before retrying.
