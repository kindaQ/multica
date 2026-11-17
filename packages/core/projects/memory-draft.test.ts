// @vitest-environment node
import { expect, it } from "vitest";
import { ProjectMemorySchema } from "../api/memory-schemas";
import { memoryDraftWrite, newMemoryWrite } from "./memory-draft";

const original = ProjectMemorySchema.parse({ id: "memory", key: "report", title: "Three headings", content: "Use three headings", summary: "Old convention", keywords: "three", state: "active", revision: 2, sources: [{ note: "User preference" }] });
it("refreshes derived metadata after a body edit and leaves provenance to the server", () => {
  const write = memoryDraftWrite({ ...original, title: "Four headings", content: "Use four headings" }, original);
  expect(write).toMatchObject({ summary: "Use four headings", keywords: "Four headings", expected_revision: 2 });
  expect(write).not.toHaveProperty("sources");
});
it("retains the extracted index for a status-only edit", () => {
  expect(memoryDraftWrite({ ...original, state: "candidate" }, original)).toMatchObject({ summary: original.summary, keywords: original.keywords });
});
it("bounds Unicode excerpts by server byte limits without splitting characters", () => {
  const write = memoryDraftWrite({ ...original, content: "验收🙂".repeat(500) }, original);
  expect(new TextEncoder().encode(write.summary).length).toBeLessThanOrEqual(1600);
  expect(write.summary).not.toContain("�");
});

it("creates an active memory with the complete body and bounded derived fields", () => {
  const body = "验收🙂".repeat(300) + "\nKeep every procedural step.";
  const write = newMemoryWrite(`  ${body}\n`, "manual-topic");
  expect(write).toMatchObject({ key: "manual-topic", content: body, state: "active", applicability: "", expected_revision: 0 });
  expect(new TextEncoder().encode(write.title).length).toBeLessThanOrEqual(180);
  expect(new TextEncoder().encode(write.summary).length).toBeLessThanOrEqual(1600);
  expect(write.title).not.toContain("�");
  expect(write.keywords).toBe(write.title);
  expect(newMemoryWrite("First line\nFull content", "topic").title).toBe("First line");
});
