// @vitest-environment node
import { expect, it } from "vitest";
import { ProjectListResponseSchema } from "./schemas";
import { parseWithFallback } from "./schema";
const project = { id: "p", workspace_id: "ws", title: "Project", description: null, icon: null, status: "planned", priority: "none", lead_type: null, lead_id: null, created_at: "", updated_at: "" };
it.each([undefined, null, 42, {}])("keeps projects available with an absent or malformed memory preview: %j", (memory_preview) => {
  const result = ProjectListResponseSchema.parse({ projects: [{ ...project, memory_preview }], total: 1 });
  expect(result.projects[0]?.memory_preview).toBe("");
});
it("preserves the preview and handles future enums", () => {
  const result = ProjectListResponseSchema.parse({ projects: [{ ...project, memory_preview: "Use MCP", status: "future", priority: "future", lead_type: "future" }], total: 1 });
  expect(result.projects[0]).toMatchObject({ memory_preview: "Use MCP", status: "planned", priority: "none", lead_type: null });
});
it("rejects a malformed project list", () => {
  const fallback = { projects: [], total: 0 };
  expect(parseWithFallback({ projects: [{ memory_preview: "Use MCP" }], total: 1 }, ProjectListResponseSchema, fallback, { endpoint: "projects" })).toBe(fallback);
});
