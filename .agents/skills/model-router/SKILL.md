---
name: model-router
description: "Use when a task would benefit from choosing a model by intent, or when delegating a one-off task to a specialized model. Teaches how to query available models, pick or create a model slot, and dispatch the task with a runtime prompt."
allowed-tools: Bash(multica *)
---

# Model router

Pick the right model for a task and delegate it to a reusable slot agent. The
slot holds only a thin behavioral boundary; the real role and task arrive at
run time in the issue description.

## When to use

- A task clearly fits a capability that a different model handles better
  (code, data analysis, long-context reading, fast short answers).
- The user asks to delegate, fan out, or use a specific model for a subtask.
- Not for trivial tasks you can do directly, and not to route work you must
  stay accountable for without review.

## Step 1: see what is available

```bash
multica models --output json
```

Each entry has `runtime_id`, `provider`, `models[]` (with `id`, `label`,
`default`) and `refreshing`. A `refreshing: true` runtime has no warm catalog
yet; its models will appear on a later call. Disabled and offline runtimes are
already excluded — this list is the real, usable inventory.

For one provider: `multica models --runtime codex --output json`.

## Step 2: pick a slot

```bash
multica slot list --output json
```

Slots are named `agent:<capability>:<provider>:<model>`, are bound to a runtime
and model, and are reused across tasks. Prefer an existing slot whose
capability and model fit the task. Reuse is the default — do not create a new
slot just because a task is new.

Choose by intent, using the model catalog as evidence, not by model name alone:

- Code, refactors, debugging: prefer a default-capable coding model from a
  code-capable provider (for example codex or claude).
- Analysis, reasoning-heavy work: prefer a model whose catalog exposes
  reasoning/thinking levels and pick the slot that matches the depth needed.
- Short, cheap, high-volume work: prefer a non-default, lighter model.
- When two slots are comparable, prefer the one already used successfully for
  a similar task. Check `multica agent tasks <slot-agent-id>` if useful.

## Step 3: create a slot only when needed

Create a slot when no existing one matches the required capability or model:

```bash
multica slot create <capability> \
  --runtime-id <runtime-id> \
  --model <model-id> \
  --provider <provider> \
  [--skill-ids <id1>,<id2>] \
  --output json
```

Use a short, stable capability token (`code`, `analysis`, `general`, `docs`).
Bind skills for durable capability (a code-review skill, a data skill); the
slot's instructions stay thin on purpose.

## Step 4: delegate with a runtime prompt

```bash
multica delegate \
  --slot 'agent:code:codex:gpt-6.2-sol' \
  --prompt '<full task prompt>' \
  --title '<short title>' \
  [--wait --timeout 600] \
  --output json
```

Write `--prompt` as the complete task: role, goal, inputs, constraints and
expected output. This is the real instruction the runner sees; the slot's own
instructions only keep it in scope. Use `--prompt-file` for long prompts.

The command creates one issue with the prompt as its description and assigns
it to the slot agent. It does not create or archive agents. With `--wait` it
polls the run and returns the final status and messages.

## Rules

- Never invent a model id or runtime id. Use only what `multica models` returns.
- Do not delegate a task you have not scoped. A vague prompt produces an
  unreliable result regardless of model.
- Keep accountability: review the delegated result before acting on it.
- If a delegated run fails, inspect `multica issue runs <issue-id>` and
  `multica issue run-messages <run-id> --issue <issue-id>` before retrying.
