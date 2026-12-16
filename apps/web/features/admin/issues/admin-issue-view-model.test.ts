// @vitest-environment node

import { describe, expect, it } from "vitest";
import type { InstanceIssue } from "@multica/core/admin";
import {
  ADMIN_RENDER_CAP,
  buildLanes,
  capIssues,
  columnOf,
  sortIssues,
  visibleCategories,
} from "./admin-issue-view-model";
import { flattenIssueTree } from "./admin-issue-table";

function issue(overrides: Partial<InstanceIssue> = {}): InstanceIssue {
  return {
    id: "i1",
    parent_issue_id: null,
    depth: 0,
    number: 1,
    key: "OPS-1",
    title: "fixture",
    status: "todo",
    priority: "none",
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
    workspace_id: "w1",
    workspace_name: "Alpha",
    workspace_slug: "alpha",
    agent_id: null,
    agent_name: "",
    completed_at: null,
    direct_task_count: 0,
    direct_token_count: 0,
    subtree_task_count: 0,
    subtree_token_count: 0,
    ...overrides,
  };
}

/** `noUncheckedIndexedAccess` is on; these assertions are about ordering, not
 *  about the index existing, so name the lookup once. */
function firstId(rows: readonly InstanceIssue[]): string | undefined {
  return rows[0]?.id;
}

function firstTitle(lanes: readonly { title: string }[]): string | undefined {
  return lanes[0]?.title;
}

describe("columnOf", () => {
  it("maps every built-in status onto its lifecycle category", () => {
    expect(columnOf(issue({ status: "backlog" }))).toBe("unstarted");
    expect(columnOf(issue({ status: "todo" }))).toBe("unstarted");
    expect(columnOf(issue({ status: "in_progress" }))).toBe("started");
    expect(columnOf(issue({ status: "blocked" }))).toBe("started");
    expect(columnOf(issue({ status: "done" }))).toBe("done");
    expect(columnOf(issue({ status: "cancelled" }))).toBe("closed");
  });

  it("falls a custom status into unstarted rather than into no column", () => {
    // The admin feed carries no status_category, so a workspace-defined status
    // cannot be resolved. Landing in unstarted keeps the card visible; dropping
    // it would make the issue invisible on the board.
    expect(columnOf(issue({ status: "awaiting_response" }))).toBe("unstarted");
  });
});

describe("visibleCategories", () => {
  it("returns the full ordered set when nothing is filtered", () => {
    expect(visibleCategories([], [])).toEqual([
      "unstarted", "started", "done", "closed",
    ]);
  });

  it("keeps a hidden column out and preserves category order", () => {
    expect(visibleCategories(["done", "closed"], [])).toEqual([
      "unstarted", "started",
    ]);
  });

  it("narrows to the focused set only when one is chosen", () => {
    expect(visibleCategories([], ["done", "started"])).toEqual(["started", "done"]);
  });

  it("applies both — a hidden category never returns via a focused set", () => {
    expect(visibleCategories(["done"], ["done", "started"])).toEqual(["started"]);
  });
});

describe("sortIssues", () => {
  it("sorts by issue number, not by string order", () => {
    const sorted = sortIssues(
      [
        issue({ id: "a", key: "OPS-10", number: 10 }),
        issue({ id: "b", key: "OPS-9", number: 9 }),
        issue({ id: "c", key: "OPS-2", number: 2 }),
      ],
      "key",
    );
    expect(sorted.map((row) => row.number)).toEqual([2, 9, 10]);
  });

  it("orders by severity, keeping an unknown priority last", () => {
    const sorted = sortIssues(
      [
        issue({ id: "a", priority: "none" }),
        issue({ id: "b", priority: "urgent" }),
        issue({ id: "c", priority: "weird-unknown" }),
        issue({ id: "d", priority: "low" }),
      ],
      "priority",
    );
    expect(sorted.map((row) => row.id)).toEqual(["b", "d", "a", "c"]);
  });

  it("sorts newest-first by default and by creation time on request", () => {
    const rows = [
      issue({ id: "old", created_at: "2026-01-01T00:00:00Z" }),
      issue({ id: "new", created_at: "2026-03-01T00:00:00Z" }),
    ];
    expect(firstId(sortIssues(rows, "updated_desc"))).toBe("old");
    expect(firstId(sortIssues(rows, "created_asc"))).toBe("old");
    expect(firstId(sortIssues(rows, "created_desc"))).toBe("new");
  });

  it("does not mutate its input", () => {
    const rows = [issue({ id: "b", number: 2 }), issue({ id: "a", number: 1 })];
    sortIssues(rows, "key");
    expect(rows.map((row) => row.id)).toEqual(["b", "a"]);
  });
});

describe("buildLanes", () => {
  it("buckets by workspace and counts each cell", () => {
    const lanes = buildLanes(
      [
        issue({ id: "1", workspace_id: "w1", workspace_name: "Alpha", status: "todo" }),
        issue({ id: "2", workspace_id: "w1", workspace_name: "Alpha", status: "done" }),
        issue({ id: "3", workspace_id: "w2", workspace_name: "Beta", status: "todo" }),
      ],
      "workspace",
      ["unstarted", "started", "done"],
      new Set(["w1"]),
      () => null,
    );
    expect(lanes.map((lane) => lane.title)).toEqual(["Alpha", "Beta"]);
    const alpha = lanes[0];
    expect(alpha?.total).toBe(2);
    expect(alpha?.cells.get("unstarted")?.map((row) => row.id)).toEqual(["1"]);
    expect(alpha?.cells.get("done")?.map((row) => row.id)).toEqual(["2"]);
    expect(alpha?.cells.get("started")).toEqual([]);
  });

  it("marks a lane read-only only when every issue in it is foreign", () => {
    const lanes = buildLanes(
      [
        issue({ id: "1", workspace_id: "w1", workspace_name: "Alpha" }),
        issue({ id: "2", workspace_id: "w2", workspace_name: "Beta" }),
      ],
      "workspace",
      ["unstarted"],
      new Set(["w1"]),
      () => null,
    );
    // The workspace grouping keys one lane per workspace, so a foreign
    // workspace can never be mistaken for an editable one.
    expect(lanes).toHaveLength(2);
    expect(lanes.find((lane) => lane.title === "Alpha")?.fullyWritable).toBe(true);
    expect(lanes.find((lane) => lane.title === "Beta")?.fullyWritable).toBe(false);
  });

  it("does not claim editability for an owner lane that mixes workspaces", () => {
    const lanes = buildLanes(
      [
        issue({ id: "1", workspace_id: "w1", workspace_name: "Alpha" }),
        issue({ id: "2", workspace_id: "w2", workspace_name: "Beta" }),
      ],
      "owner",
      ["unstarted"],
      new Set(["w1"]),
      () => "same-owner",
    );
    expect(lanes).toHaveLength(1);
    expect(lanes[0]?.fullyWritable).toBe(false);
  });

  it("collects unassigned agents into one trailing lane", () => {
    const lanes = buildLanes(
      [
        issue({ id: "1", agent_id: null }),
        issue({ id: "2", agent_id: "a1", agent_name: "Builder" }),
      ],
      "agent",
      ["unstarted"],
      new Set(["w1"]),
      () => null,
    );
    expect(lanes.map((lane) => lane.title).sort()).toEqual(["Builder", "未分配 Agent"]);
  });

  it("puts the busiest lane first so the board does not open on empty rows", () => {
    const lanes = buildLanes(
      [
        issue({ id: "1", workspace_id: "w1", workspace_name: "Quiet" }),
        issue({ id: "2", workspace_id: "w2", workspace_name: "Busy" }),
        issue({ id: "3", workspace_id: "w2", workspace_name: "Busy" }),
      ],
      "workspace",
      ["unstarted"],
      new Set<string>(),
      () => null,
    );
    expect(firstTitle(lanes)).toBe("Busy");
    expect(lanes[0]?.total).toBe(2);
  });
});

describe("capIssues", () => {
  it("passes a short list through untouched", () => {
    const rows = [issue()];
    expect(capIssues(rows)).toEqual({ issues: rows, truncated: 0, total: 1 });
  });

  it("caps and reports how many rows were withheld", () => {
    const rows = Array.from({ length: 10 }, (_, index) => issue({ id: `i${index}` }));
    const result = capIssues(rows, 4);
    expect(result.issues).toHaveLength(4);
    expect(result.truncated).toBe(6);
    expect(result.total).toBe(10);
  });

  it("defaults to the shared render cap", () => {
    const rows = Array.from({ length: ADMIN_RENDER_CAP + 5 }, (_, index) => issue({ id: `i${index}` }));
    expect(capIssues(rows).issues).toHaveLength(ADMIN_RENDER_CAP);
  });
});

describe("flattenIssueTree", () => {
  it("nests children under their parent", () => {
    const rows = [
      issue({ id: "p", parent_issue_id: null }),
      issue({ id: "c", parent_issue_id: "p" }),
    ];
    expect(flattenIssueTree(rows, new Set()).map((row) => [row.row.id, row.depth])).toEqual([
      ["p", 0],
      ["c", 1],
    ]);
  });

  it("collapses a subtree without dropping it", () => {
    const rows = [
      issue({ id: "p", parent_issue_id: null }),
      issue({ id: "c", parent_issue_id: "p" }),
    ];
    const flat = flattenIssueTree(rows, new Set(["p"]));
    expect(flat.map((row) => row.row.id)).toEqual(["p"]);
    expect(flat[0]?.hasChildren).toBe(true);
  });

  it("keeps an orphan child visible at the root when its parent is filtered out", () => {
    // Filtering must never make work disappear: a child whose parent is outside
    // the result set is hoisted rather than dropped.
    const rows = [issue({ id: "c", parent_issue_id: "missing" })];
    expect(flattenIssueTree(rows, new Set())).toHaveLength(1);
  });
});