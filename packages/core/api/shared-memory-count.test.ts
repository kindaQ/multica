// @vitest-environment node
import { afterEach, expect, it, vi } from "vitest";
import { ApiClient } from "./client";

afterEach(() => vi.unstubAllGlobals());

it("reads the workspace count endpoint and preserves zero", async () => {
  const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ count: 0 }), { status: 200 }));
  vi.stubGlobal("fetch", fetch);
  expect(await new ApiClient("https://api.example.test").countSharedMemories("workspace")).toEqual({ count: 0 });
  expect(fetch.mock.calls[0]?.[0]).toBe("https://api.example.test/api/workspaces/workspace/shared-memories/count");
});

it("rejects a malformed count instead of displaying an empty scope", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({ count: "3" }), { status: 200 })));
  await expect(new ApiClient("https://api.example.test").countSharedMemories("workspace")).rejects.toThrow("Invalid memory count response");
});
