# YAML workflow engine

A workflow turns an issue into a sequence of tasks. **Agents report what happened. The server chooses the next stage** from the published YAML, assigns its role and waits for any required human decision.

The [issue review example](../examples/workflows/issue-review/workflow.yaml) turns a request into acceptance criteria. It runs on the original issue and needs no external actions.

```mermaid
flowchart LR
  I[Issue] --> D[Planner drafts criteria]
  D --> R[Leader reviews]
  R -->|rework| D
  R -->|completed| A{User decision}
  A -->|decline| D
  A -->|approve| E[Done]
```

## Try the example locally

From the repository root, build the CLI from this checkout. These commands read local files and require no server, user credentials or running agents.

```sh
(cd server && go build -o ../multica ./cmd/multica)
bundle=examples/workflows/issue-review
./multica workflow validate "$bundle"
./multica workflow describe "$bundle"
./multica workflow stages "$bundle"
./multica workflow paths "$bundle" --input "$bundle/paths.json"
```

[paths.json](../examples/workflows/issue-review/paths.json) exercises direct review and one revision. Both paths should report `waits_approval: true` on the last review and `terminal: "$done"`. The simulator follows the approved route. It neither supplies a real approval nor executes tasks or scripts.

## Define a workflow

Keep `workflow.yaml` at the bundle root. Put the [role instructions](../examples/workflows/issue-review/roles/planner.md) in `roles/` and the [stage skill](../examples/workflows/issue-review/skills/workflow-stage/SKILL.md) in `skills/`. The CLI also collects files under `context/` and `actions/`. Keep credentials outside these directories.

| Decision | YAML |
| --- | --- |
| Where does work begin? | `entry` names the first stage. `issue_scope: root` uses the assigned issue. The default creates a delivery child. |
| Who runs a stage? | `role` selects a squad member. `role_instructions` maps roles to files. Each agent stage lists its `skills`. |
| Where does a result go? | Each transition matches an `outcome` and optional `when` conditions. Every allowed combination must resolve to exactly one route for `completed`. Use `$done` to finish. |
| What can change the route? | Declare finite `variables` and their `defaults`. The entry stage may set them on completion. Later stages declare the variables they can change in `updates`. |
| When does a person decide? | `approval_outcomes` holds the transition for approval. `decline_next` routes a declined result. `rework_cycles` limits automatic revisions before human intervention. |
| What evidence is needed? | `required_artifacts` names mandatory artifact kinds. `actions` can run bundled Node.js scripts to verify or publish results. Review executable files before enabling a bundle. |

## Run it in a workspace

Use a server, daemon and CLI built with the workflow engine. Apply the server migrations and authenticate the CLI as a workspace administrator. In a test workspace, configure a squad with one agent in each of the `planner` and `leader` roles. The latter must be the squad leader. Both need available runtimes. Finish or cancel pending and running unmanaged tasks before enabling the first workflow.

**Enabling a release changes workspace configuration.** It synchronizes instructions and skill bindings for matching agents across squads, updates same-named skills and routes new assignments through the workflow. Publish without `--enable` to inspect a draft first.

```sh
./multica workflow publish "$bundle"
./multica workflow releases
./multica workflow publish "$bundle" --enable
```

Open **Workflows** to inspect the graph and stage resources. Assign a new issue to the squad, for example “Add a button that clears the search text and restores all results.” Use `./multica workflow list` and `./multica workflow get <instance-id>` to inspect progress.

1. The planner reads `multica workflow context` and returns a JSON result with `outcome`, `summary` and the criteria in `handoff`. The daemon submits that result for the current task.
2. The leader can request `rework` or return `completed` with a user-facing notification. The server creates an issue comment and publishes a comment event. The review waits for approval.
3. Reply to that review with approval or requested changes. The server checks the source message and the result being reviewed. Approval marks the issue done. Declining sends it back to the planner.

Existing instances **keep the release they started with**. To change a bundle, publish the edited files with a new `version` or pass `--release-version`.

## Diagnose a stopped run

Inspect the current step, events and action receipts with `workflow get`. A blocked step needs the missing input or capability. A human response must identify the actual comment or chat message and the reviewed result. When an external action has an unknown outcome, verify what happened before using `workflow reconcile-action` to avoid repeating a side effect.

## Source guide

- [Definition and validation](../server/internal/workflow/definition.go), [routing and result checks](../server/internal/workflow/result.go) and [path simulation](../server/internal/workflow/simulate.go)
- [Workspace assignment](../server/internal/service/workflow_workspace.go), [dispatch and decisions](../server/internal/service/workflow.go) and [notification delivery](../server/internal/service/workflow_notifications.go)
- [Daemon execution](../server/internal/daemon/workflow.go), [CLI commands](../server/cmd/multica/cmd_workflow.go) and [workflow viewer](../packages/views/workflows/components/workflows-page.tsx)

Run `go test ./internal/workflow` from `server/` for the rule tests. With the development database configured, run `go test ./internal/handler -run TestWorkflowExampleRequiresApprovalAfterRework` for the example's dispatch, revision and approval test.
