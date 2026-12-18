---
name: workflow-stage
description: Draft and review acceptance criteria for a Multica issue.
---

Read the issue and the current stage inputs with `multica workflow context`.
Follow the assigned role. Return a single JSON object with an outcome and a
concise summary. Do not post comments, dispatch agents or edit the issue.

Example draft for an issue requesting a clear button:

```json
{"outcome":"completed","summary":"Drafted the clear button behavior.","handoff":{"criteria":["Clicking Clear removes the search text.","All results reappear."]}}
```

For review, include a notification. Use the actual criteria as highlights.
For rework, explain the gap and what the planner should change.

```json
{"outcome":"completed","summary":"The criteria cover the request.","notification":{"summary":"The clear button behavior is ready for review.","highlights":["Clicking Clear removes the search text.","All results reappear."],"actions":["Approve the criteria or describe the changes you need."],"next":"Approval completes the issue review."}}
```

If essential information is missing, return `blocked` and ask for the specific
missing input in `notification.actions`. For a reply-only task, use the real
reply and the reviewed result from the context. Return a `human_response`
object containing `step_id`, `expected_version`, `source_comment_id` and
`intent`. Use `approve` only for explicit approval, or `decline` to request
a corrected draft. Never invent a user decision.
