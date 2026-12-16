// @vitest-environment node
import { describe, expect, it } from "vitest";
import { parseWithFallback } from "./schema";
import { MemoryJobSchema, EMPTY_PROJECT_MEMORIES, ProjectMemoryCountSchema, ProjectMemoriesSchema, ProjectMemorySchema } from "./memory-schemas";

describe("project memory API boundary", () => {
  it("accepts zero counts and rejects missing or malformed counts", () => {
    expect(ProjectMemoryCountSchema.parse({ count: 0 }).count).toBe(0);
    for (const raw of [{}, { count: null }, { count: -1 }, { count: 1.5 }, { count: "2" }]) {
      expect(parseWithFallback(raw, ProjectMemoryCountSchema.nullable(), null, { endpoint: "memories/count" })).toBeNull();
    }
  });
  it("accepts older optional fields and preserves unknown states as candidates", () => {
    const entry = ProjectMemorySchema.parse({ id: "m", key: "browser", title: "Browser", content: "Use MCP", revision: 2, state: "future-state" });
    expect(entry.state).toBe("candidate");
    expect(entry.sources).toEqual([]);
    expect(entry.curated).toBe(false);
    expect(ProjectMemoriesSchema.parse({ entries: [entry], jobs: null }).jobs).toEqual([]);
  });
  it("keeps malformed lists from reaching the page", () => {
    const result = parseWithFallback({ entries: [{ id: "m", revision: "broken" }] }, ProjectMemoriesSchema, EMPTY_PROJECT_MEMORIES, { endpoint: "memories" });
    expect(result).toEqual(EMPTY_PROJECT_MEMORIES);
  });
  it("rejects writes with a missing revision instead of creating an editable fake row", () => {
    expect(ProjectMemorySchema.safeParse({ id: "m", key: "k", title: "t", content: "c" }).success).toBe(false);
  });
});

it("parses shared entries and tolerates missing or unknown scope", () => {
  const entry = { id: "m", key: "browser", title: "Browser", content: "Use MCP", revision: 1 };
  expect(ProjectMemorySchema.parse({ ...entry, scope: "workspace" }).scope).toBe("workspace");
  expect(ProjectMemorySchema.parse(entry).scope).toBeUndefined();
  expect(ProjectMemorySchema.parse({ ...entry, scope: "future" }).scope).toBe("project");
});

it("accepts idle jobs and tolerates malformed optional scheduling fields", () => {
 const job = MemoryJobSchema.parse({ id: "job", state: "waiting_idle", available_at: null, source_title: 42 });
 expect(job.state).toBe("waiting_idle");
 expect(job.available_at).toBe("");
 expect(job.source_title).toBe("");
 expect(MemoryJobSchema.parse({id:"job",state:"future"}).state).toBe("pending");
});


it("tolerates malformed review metadata without inventing a no-op outcome", () => {
  const job = MemoryJobSchema.parse({ id: "j", result_available: "yes", changes: [{ action: "unknown" }], run: { id: 123 }, executed_at: null, source_kind: "new_kind" });
  expect(job.result_available).toBe(false);
  expect(job.changes).toEqual([]);
  expect(job.run).toBeNull();
  expect(job.executed_at).toBe("");
  expect(job.source_kind).toBe("unknown");
  expect(MemoryJobSchema.parse({ id: "old" }).result_available).toBeUndefined();
});

it("parses review comparisons while accepting older review responses", () => {
  const newer = MemoryJobSchema.parse({ id: "job", changes: [{ memory_id: "memory", title: "New title", action: "updated", before_title: "Old title", before_content: "Long instructions", after_content: "Short instruction" }] });
  expect(newer.changes?.[0]).toMatchObject({ before_content: "Long instructions", after_content: "Short instruction" });
  expect(MemoryJobSchema.parse({ id: "old", changes: [{ memory_id: "memory", title: "Existing", action: "updated" }] }).changes?.[0]?.before_content).toBeUndefined();
});
