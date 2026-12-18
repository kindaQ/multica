import type { WorkflowAction, WorkflowDefinition, WorkflowStage, WorkflowTransition } from "./types";

export interface WorkflowEdge {
  from: string;
  to: string;
  outcome: string;
  conditions: string[];
  isLoop: boolean;
}

export interface WorkflowNode {
  key: string;
  title: string;
  role: string;
  kind: string;
  isEntry: boolean;
  isTerminal: boolean;
  skills: string[];
  requiredArtifacts: string[];
  publishedArtifacts: string[];
  approvalOutcomes: string[];
  approvalWhen: Record<string, string>;
  declineNext?: string;
  actions: WorkflowAction[];
  notify: boolean;
  notifyStart: boolean;
  issueScope: string;
  updates: string[];
  maxVisits?: number;
  reworkApprovalAfter?: number;
  transitions: WorkflowTransition[];
  hasLoop: boolean;
}

export interface WorkflowGraph {
  nodes: WorkflowNode[];
  edges: WorkflowEdge[];
  reachable: Set<string>;
  unreachable: string[];
  roles: string[];
  entry?: string;
}

export const WORKFLOW_DONE = "$done";

/** Fixed-value scenario preview. Unselected variables retain all branches. */
export function buildWorkflowGraph(definition: WorkflowDefinition, filters: Record<string, string> = {}): WorkflowGraph {
  const stages = definition.stages ?? {};
  const keys = Object.keys(stages).sort();
  const entry = stages[definition.entry] ? definition.entry : undefined;
  const nodes: WorkflowNode[] = [];
  const edges: WorkflowEdge[] = [];
  const matches = (when: Record<string, string> = {}) => Object.entries(when).every(([key, value]) => !filters[key] || filters[key] === value);

  function addNode(key: string, stage: WorkflowStage, terminal = false) {
    nodes.push({
      key, title: stage.title || key, role: stage.role || "", kind: stage.kind || "agent",
      isEntry: key === entry, isTerminal: terminal,
      skills: stage.skills ?? [], requiredArtifacts: stage.required_artifacts ?? [], publishedArtifacts: stage.published_artifacts ?? [],
      approvalOutcomes: stage.approval_outcomes ?? [], approvalWhen: stage.approval_when ?? {}, declineNext: stage.decline_next,
      actions: stage.actions ?? [], notify: stage.notify !== false,
      notifyStart: stage.notify_start === true || (key === entry && stage.notify !== false),
      issueScope: stage.issue_scope || definition.issue_scope || "delivery", updates: key === entry ? Object.keys(definition.variables ?? {}) : stage.updates ?? [],
      maxVisits: stage.max_visits, reworkApprovalAfter: stage.rework_approval_after,
      transitions: stage.transitions ?? [], hasLoop: false,
    });
  }
  for (const key of keys) {
    const stage = stages[key]!;
    addNode(key, stage);
    for (const transition of stage.transitions ?? []) {
      if (!transition.next || !matches(transition.when)) continue;
      edges.push({from: key, to: transition.next, outcome: transition.outcome,
        conditions: Object.entries(transition.when ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([k, v]) => `${k}=${v}`), isLoop: false});
    }
    if (stage.decline_next && matches(stage.approval_when)) {
      edges.push({from: key, to: stage.decline_next, outcome: "decline", conditions: Object.entries(stage.approval_when ?? {}).map(([k, v]) => `${k}=${v}`), isLoop: false});
    }
  }
  if (edges.some(edge => edge.to === WORKFLOW_DONE)) {
    addNode(WORKFLOW_DONE, {title: WORKFLOW_DONE, role: "", skills: [], transitions: []}, true);
  }
  const byKey = new Map(nodes.map(node => [node.key, node]));
  const outgoing = new Map(nodes.map(node => [node.key, edges.filter(edge => edge.from === node.key)
    .sort((a, b) => Number(b.outcome === "completed") - Number(a.outcome === "completed") || a.to.localeCompare(b.to))]));
  // Only DFS back edges form feedback paths. Shared descendants are joins.
  const visited = new Set<string>();
  const active = new Set<string>();
  function visit(key: string) {
    visited.add(key); active.add(key);
    for (const edge of outgoing.get(key) ?? []) {
      if (!byKey.has(edge.to)) continue;
      if (active.has(edge.to)) {
        edge.isLoop = true;
        byKey.get(edge.from)!.hasLoop = true;
        byKey.get(edge.to)!.hasLoop = true;
      } else if (!visited.has(edge.to)) visit(edge.to);
    }
    active.delete(key);
  }
  if (entry) visit(entry);
  const reachable = new Set(visited);
  const unreachable = keys.filter(key => !reachable.has(key));
  for (const key of keys) if (!visited.has(key)) visit(key);
  const filtered = Object.values(filters).some(Boolean);
  const visibleNodes = filtered ? nodes.filter(node => reachable.has(node.key)) : nodes;
  const visible = new Set(visibleNodes.map(node => node.key));
  return {nodes: visibleNodes, edges: edges.filter(edge => visible.has(edge.from) && visible.has(edge.to)),
    reachable, unreachable: filtered ? [] : unreachable, roles: [...new Set(visibleNodes.map(node => node.role).filter(Boolean))], entry};
}

export const NODE_WIDTH = 224;
export const NODE_HEIGHT = 104;
const COLUMN_GAP = 64;
const ROW_GAP = 144;
const MARGIN = 56;

export interface WorkflowPosition { key: string; x: number; y: number }
export interface WorkflowLayout {
  nodes: WorkflowPosition[];
  edges: { edge: WorkflowEdge; alternatives: WorkflowEdge[]; path: string; labelX: number; labelY: number }[];
  width: number;
  height: number;
}

/** Rank the DAG after removing feedback edges; preserve joins and isolated stages. */
export function layoutWorkflowGraph(graph: WorkflowGraph): WorkflowLayout {
  const indegree = new Map(graph.nodes.map(node => [node.key, 0]));
  const ranks = new Map(graph.nodes.map(node => [node.key, 0]));
  const forward = graph.edges.filter(edge => !edge.isLoop);
  for (const edge of forward) indegree.set(edge.to, (indegree.get(edge.to) ?? 0) + 1);
  const queue = graph.nodes.filter(node => !indegree.get(node.key)).map(node => node.key);
  while (queue.length) {
    const key = queue.shift()!;
    for (const edge of forward.filter(edge => edge.from === key)) {
      ranks.set(edge.to, Math.max(ranks.get(edge.to) ?? 0, (ranks.get(key) ?? 0) + 1));
      indegree.set(edge.to, indegree.get(edge.to)! - 1);
      if (!indegree.get(edge.to)) queue.push(edge.to);
    }
  }
  const rows = new Map<number, string[]>();
  for (const node of graph.nodes) {
    const rank = ranks.get(node.key)!;
    rows.set(rank, [...(rows.get(rank) ?? []), node.key]);
  }
  const columns = Math.max(1, ...[...rows.values()].map(row => row.length));
  const mainWidth = columns * (NODE_WIDTH + COLUMN_GAP) - COLUMN_GAP + MARGIN * 2;
  const nodes = [...rows.entries()].sort(([a], [b]) => a - b).flatMap(([rank, row]) => row.map((key, column) => ({key,
    x: (mainWidth - (row.length * (NODE_WIDTH + COLUMN_GAP) - COLUMN_GAP)) / 2 + column * (NODE_WIDTH + COLUMN_GAP),
    y: MARGIN + rank * (NODE_HEIGHT + ROW_GAP)})));
  const positions = new Map(nodes.map(node => [node.key, node]));
  let sideLanes = 0;
  const groups = new Map<string, WorkflowEdge[]>();
  for (const edge of graph.edges) {
    const key = JSON.stringify([edge.from, edge.to]);
    groups.set(key, [...(groups.get(key) ?? []), edge]);
  }
  const connections = [...groups.values()];
  const edges = connections.map(alternatives => {
    const edge = alternatives[0]!;
    const from = positions.get(edge.from)!;
    const to = positions.get(edge.to)!;
    const siblings = connections.map(group => group[0]!).filter(other => other.from === edge.from);
    const index = siblings.indexOf(edge);
    const sx = from.x + NODE_WIDTH * (index + 1) / (siblings.length + 1);
    const sy = from.y + NODE_HEIGHT;
    const tx = to.x + NODE_WIDTH / 2;
    const ty = to.y;
    if (edge.from === edge.to) {
      const right = from.x + NODE_WIDTH;
      const top = from.y + 24;
      const bottom = from.y + NODE_HEIGHT - 24;
      return {edge, alternatives, path: `M ${right} ${bottom} H ${right + 32} V ${top} H ${right}`,
        labelX: right + 32, labelY: (top + bottom) / 2};
    }
    if (edge.isLoop || ty - sy > ROW_GAP + 1) {
      const lane = mainWidth + 24 + sideLanes++ * 18;
      const startY = sy + 22 + index * 6;
      const endY = ty - 22;
      return {edge, alternatives, path: `M ${sx} ${sy} V ${startY} H ${lane} V ${endY} H ${tx} V ${ty}`,
        labelX: lane, labelY: (startY + endY) / 2};
    }
    const mid = (sy + ty) / 2;
    return {edge, alternatives, path: `M ${sx} ${sy} C ${sx} ${mid}, ${tx} ${mid}, ${tx} ${ty}`,
      labelX: (sx + tx) / 2, labelY: mid};
  });
  return {nodes, edges, width: mainWidth + (sideLanes ? 170 + sideLanes * 18 : 0),
    height: Math.max(MARGIN, ...nodes.map(node => node.y + NODE_HEIGHT)) + MARGIN};
}
