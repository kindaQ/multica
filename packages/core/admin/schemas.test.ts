import { describe, expect, it } from "vitest";
import { parseWithFallback } from "../api/schema";
import { InstanceAdminDimensionSchema, InstanceAdminTasksSchema, InstanceOverviewSchema, InstanceUsersSchema } from "./schemas";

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
        completed_task_count: 4,
        failed_task_count: 0,
        token_count: 200,
      },
    });
    expect(parsed.trend).toEqual([]);
    expect(parsed.issue_trend).toEqual([]);
    expect(parsed.counts.task_count).toBe(5);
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

  it("falls back when task analytics responses are malformed", () => {
    const tasksFallback = { tasks: [], total: 0 };
    expect(parseWithFallback({tasks:[{id:7}]},InstanceAdminTasksSchema,tasksFallback,{endpoint:"test"})).toBe(tasksFallback);
    const dimensionFallback = null;
    expect(parseWithFallback({entity:{id:"x",dimension:"unknown"}},InstanceAdminDimensionSchema.nullable(),dimensionFallback,{endpoint:"test"})).toBeNull();
  });
});
