// @vitest-environment node
import { describe, expect, it } from "vitest";
import { buildWorkflowGraph, layoutWorkflowGraph, NODE_HEIGHT, NODE_WIDTH } from "./graph";
import type { WorkflowDefinition, WorkflowStage } from "./types";

const stage = (next: string[], extra: Partial<WorkflowStage> = {}): WorkflowStage => ({title: "Stage", role: "worker", skills: [], transitions: next.map(to => ({outcome: "completed", next: to})), ...extra});
const definition = (stages: Record<string, WorkflowStage>): WorkflowDefinition => ({api_version: "multica/v1", name: "test", version: "1", entry: "a", roles: ["worker"], stages});

describe("workflow graph", () => {
  it("preserves joins and marks only feedback edges including self loops", () => {
    const graph = buildWorkflowGraph(definition({d: stage(["b", "d", "$done"]), c: stage(["d"]), b: stage(["d"]), a: stage(["b", "c"])}));
    expect(graph.edges.filter(edge => edge.isLoop).map(edge => `${edge.from}:${edge.to}`)).toEqual(["d:b", "d:d"]);
    expect(graph.edges.find(edge => edge.from === "c" && edge.to === "d")?.isLoop).toBe(false);
    expect(graph.nodes.find(node => node.key === "$done")?.isTerminal).toBe(true);
    const layout = layoutWorkflowGraph(graph);
    for (const edge of graph.edges.filter(edge => !edge.isLoop)) {
      expect(layout.nodes.find(n => n.key === edge.to)!.y).toBeGreaterThan(layout.nodes.find(n => n.key === edge.from)!.y);
    }
    for (const a of layout.nodes) for (const b of layout.nodes) {
      if (a.key === b.key) continue;
      expect(Math.abs(a.x - b.x) >= NODE_WIDTH || Math.abs(a.y - b.y) >= NODE_HEIGHT).toBe(true);
    }
    expect(layout.edges.every(edge => !edge.path.includes("NaN"))).toBe(true);
  });
  it("filters conditional routes and includes decline paths, leaving unconstrained branches", () => {
    const def = definition({a: stage([], {transitions: [{outcome: "completed", when: {flow: "simple"}, next: "b"}, {outcome: "completed", when: {flow: "normal"}, next: "c"}]}),
      b: stage(["$done"], {approval_when: {writeback: "yes"}, decline_next: "d"}), c: stage(["$done"]), d: stage(["$done"]), orphan: stage(["orphan"])});
    expect(buildWorkflowGraph(def).unreachable).toEqual(["orphan"]);
    const graph = buildWorkflowGraph(def, {flow: "simple"});
    expect(graph.nodes.map(node => node.key)).toEqual(["a", "b", "d", "$done"]);
    expect(graph.edges.some(edge => edge.outcome === "decline")).toBe(true);
    expect(buildWorkflowGraph(def, {flow: "simple", writeback: "no"}).nodes.some(node => node.key === "d")).toBe(false);
  });
  it("keeps isolated cycles visible without hanging and tolerates absent entry", () => {
    const graph = buildWorkflowGraph({...definition({b: stage(["c"]), c: stage(["b"])}), entry: "missing"});
    expect(graph.unreachable).toEqual(["b", "c"]);
    expect(graph.edges.filter(edge => edge.isLoop)).toHaveLength(1);
    expect(layoutWorkflowGraph(graph).nodes).toHaveLength(2);
  });
  it("matches effective notification defaults and preserves unknown stage kinds", () => {
    const graph = buildWorkflowGraph(definition({a: stage(["b"]), b: stage(["$done"], {kind: "future", notify: false, notify_start: true, max_visits: 4, updates: ["flow"]})}));
    expect(graph.nodes[0]).toMatchObject({notifyStart: true, notify: true});
    expect(graph.nodes[1]).toMatchObject({kind: "future", notify: false, notifyStart: true, maxVisits: 4, updates: ["flow"]});
  });
});
