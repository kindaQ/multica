// @vitest-environment node
import { expect, it } from "vitest";
import { WorkspaceSchema } from "./workspace-schema";
const workspace = { id: "ws", name: "Team", slug: "team", issue_prefix: "TM", created_at: "", updated_at: "" };
it("defaults missing memory settings to disabled", () => {
  expect(WorkspaceSchema.parse(workspace).settings.project_memory_enabled).toBe(false);
  expect(WorkspaceSchema.parse({ ...workspace, settings: { other: 1 } }).settings).toEqual({ other: 1, project_memory_enabled: false });
});
it("preserves explicit false and rejects malformed responses", () => {
  expect(WorkspaceSchema.parse({ ...workspace, settings: { project_memory_enabled: false } }).settings.project_memory_enabled).toBe(false);
  expect(WorkspaceSchema.safeParse({ ...workspace, settings: { project_memory_enabled: "false" } }).success).toBe(false);
  expect(WorkspaceSchema.safeParse({ settings: {} }).success).toBe(false);
});
