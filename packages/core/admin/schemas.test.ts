// @vitest-environment node
import { describe, expect, it } from "vitest";
import { parseWithFallback } from "../api/schema";
import { InstanceAdminDimensionSchema, InstanceIssueTaskDetailSchema, InstanceIssueTasksSchema, InstanceOverviewSchema, InstanceUsersSchema } from "./schemas";

describe("instance admin API schemas", () => {
  it("defaults additive fields without dropping valid overview data", () => {
    const parsed = InstanceOverviewSchema.parse({
      counts: {
        user_count: 2,
        workspace_count: 1,
        issue_count: 3,
        agent_count: 1,
        runtime_count: 1,
        task_count: 5,
        active_task_count: 1,
        running_task_count: 1,
        running_agent_count: 1,
        running_issue_count: 1,
        completed_task_count: 4,
        failed_task_count: 0,
        token_count: 200,
      },
    });
    expect(parsed.trend).toEqual([]);
    expect(parsed.issue_trend).toEqual([]);
    expect(parsed.tool_analytics.summary.call_count).toBe(0);
    expect(parsed.tool_analytics.top_tools).toEqual([]);
    expect(parsed.counts.task_count).toBe(5);
    expect(parsed.counts.completed_issue_count).toBe(0);
    expect(parsed.counts.blocked_issue_count).toBe(0);
  });

  it("reads issue counts and rejects malformed values", () => {
    expect(InstanceOverviewSchema.parse({ counts: { completed_issue_count: 7 } }).counts.completed_issue_count).toBe(7);
    expect(InstanceOverviewSchema.safeParse({ counts: { completed_issue_count: "7" } }).success).toBe(false);
    expect(InstanceOverviewSchema.parse({ counts: { blocked_issue_count: 2 } }).counts.blocked_issue_count).toBe(2);
    expect(InstanceOverviewSchema.safeParse({ counts: { blocked_issue_count: "2" } }).success).toBe(false);
  });

  it("falls back to an empty list for malformed user payloads", () => {
    const fallback = { users: [] };
    const parsed = parseWithFallback(
      { users: [{ id: 42, email: "invalid" }] },
      InstanceUsersSchema,
      fallback,
      { endpoint: "test" },
    );
    expect(parsed).toBe(fallback);
  });

  it("falls back when dimension analytics responses are malformed", () => {
    const dimensionFallback = null;
    expect(parseWithFallback({entity:{id:"x",dimension:"unknown"}},InstanceAdminDimensionSchema.nullable(),dimensionFallback,{endpoint:"test"})).toBeNull();
  });

  it("parses issue task drilldown payloads and rejects malformed task ids", () => {
    const task = { id: "task-1", issue_id: "issue-1", agent_id: "agent-1", runtime_id: "runtime-1" };
    expect(InstanceIssueTasksSchema.parse({ tasks: [task] }).tasks[0]?.tool_call_count).toBe(0);
    expect(InstanceIssueTaskDetailSchema.parse({ task, usage: [], tool_metrics: [], tool_messages: [] }).task.duration_ms).toBe(0);
    expect(InstanceIssueTasksSchema.safeParse({ tasks: [{ ...task, id: 7 }] }).success).toBe(false);
  });
});
