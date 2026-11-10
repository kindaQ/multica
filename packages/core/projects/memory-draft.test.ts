// @vitest-environment node
import { expect, it } from "vitest";
import { ProjectMemorySchema } from "../api/memory-schemas";
import { memoryDraftWrite } from "./memory-draft";

const original = ProjectMemorySchema.parse({ id: "memory", key: "report", title: "Three headings", content: "Use three headings", summary: "Old convention", keywords: "three", state: "active", revision: 2, sources: [{ note: "User preference" }] });
it("refreshes derived metadata after a body edit and preserves provenance", () => {
  const write = memoryDraftWrite({ ...original, title: "Four headings", content: "Use four headings" }, original);
  expect(write).toMatchObject({ summary: "Use four headings", keywords: "Four headings", expected_revision: 2, sources: original.sources });
});
it("retains the extracted index for a status-only edit", () => {
  expect(memoryDraftWrite({ ...original, state: "candidate" }, original)).toMatchObject({ summary: original.summary, keywords: original.keywords });
});
it("bounds Unicode excerpts by server byte limits without splitting characters", () => {
  const write = memoryDraftWrite({ ...original, content: "验收🙂".repeat(500) }, original);
  expect(new TextEncoder().encode(write.summary).length).toBeLessThanOrEqual(1600);
  expect(write.summary).not.toContain("�");
});
