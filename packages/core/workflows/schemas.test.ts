// @vitest-environment node
import { WorkflowStageResourcesSchema, EMPTY_WORKFLOW_STAGE_RESOURCES, WorkflowReleaseFileSchema } from "./schemas";
import { describe, expect, it } from "vitest";
import { WorkflowReleaseListSchema, WorkflowReleaseSchema } from "./schemas";
import { buildWorkflowGraph } from "./graph";
import { parseWithFallback } from "../api/schema";
import { EMPTY_WORKFLOW_RELEASE } from "./schemas";

describe("workflow response boundaries", () => {
  it("accepts an older list without enabled and rejects non-boolean flags", () => {
    const rows = WorkflowReleaseListSchema.parse([{id: "old"}, {id: "malformed", enabled: "true"}, {id: "current", enabled: true}]);
    expect(rows.map(row => row.enabled)).toEqual([false, false, true]);
    expect(WorkflowReleaseListSchema.parse(null)).toEqual([]);
  });
  it("survives malformed nested fields and unknown enums without crashing the graph", () => {
    const release = parseWithFallback({definition: {entry: "a", stages: {a: {kind: "future", skills: null, transitions: [null, {next: "$done", outcome: "future"}], actions: [null], approval_when: 4}}}}, WorkflowReleaseSchema, EMPTY_WORKFLOW_RELEASE, {endpoint: "test"});
    const graph = buildWorkflowGraph(release.definition);
    expect(graph.nodes[0]?.kind).toBe("future");
    expect(graph.edges[0]?.outcome).toBe("future");
    expect(graph.nodes[0]?.skills).toEqual([]);
    expect(graph.nodes[0]?.approvalWhen).toEqual({});
  });
  it("returns safe empty shapes for wholly malformed responses", () => {
    const release = WorkflowReleaseSchema.parse(null);
    expect(release.definition.stages).toEqual({});
  });
});

it("handles missing and malformed node resources and file responses", () => {
  expect(WorkflowStageResourcesSchema.parse(null)).toEqual(EMPTY_WORKFLOW_STAGE_RESOURCES);
  expect(WorkflowStageResourcesSchema.parse({role: 2, agents: [null], skills: [{name: "plan", path: "skills/plan/SKILL.md", files: null}]})).toEqual({
    role: "", context_file: "", role_file: "", agents: [],
    skills: [{name: "plan", path: "skills/plan/SKILL.md", files: [], workspace_skill_id: ""}],
  });
  expect(WorkflowReleaseFileSchema.parse({path: "empty.md", content: ""})).toEqual({path: "empty.md", content: ""});
  expect(WorkflowReleaseFileSchema.parse({path: null, content: 123})).toEqual({path: "", content: ""});
});
