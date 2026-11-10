import { beforeEach, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@multica/core/i18n/react";
import { api } from "@multica/core/api";
import enProjects from "../../locales/en/projects.json";
import enCommon from "../../locales/en/common.json";
import { ProjectMemorySection } from "./project-memory-section";

vi.mock("@multica/core/hooks", () => ({ useWorkspaceId: () => "ws" }));
vi.mock("@multica/core/paths", () => ({ useWorkspacePaths: () => ({ projectMemories: (id: string) => `/ws/projects/${id}/memories` }) }));
vi.mock("../../navigation", () => ({ AppLink: ({ href, children, "aria-label": label }: { href: string; children: React.ReactNode; "aria-label"?: string }) => <a href={href} aria-label={label}>{children}</a> }));
vi.mock("@multica/core/api", () => ({ api: { countProjectMemories: vi.fn(), listProjectMemories: vi.fn(), saveProjectMemory: vi.fn(), deleteProjectMemory: vi.fn(), requestProjectMemory: vi.fn() } }));
const entry = { id: "m", key: "browser", title: "Browser testing", summary: "Use authenticated browser", content: "Use MCP", revision: 3, state: "active", applicability: "testing", keywords: "browser", curated: true, sources: [], updated_at: "" };
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.countProjectMemories).mockResolvedValue({ count: 1 });
  vi.mocked(api.listProjectMemories).mockResolvedValue({ entries: [entry as Awaited<ReturnType<typeof api.listProjectMemories>>["entries"][number]], revision: 3, jobs: [], manager_id: "manager", has_more: false });
});
function mount(preview?: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><I18nProvider locale="en" resources={{ en: { projects: enProjects, common: enCommon } }}><ProjectMemorySection projectId="project" projectTitle="Example" preview={preview} /></I18nProvider></QueryClientProvider>);
}
it.each([0, 177])("links the sidebar memory count %i to the dedicated page", async (count) => {
  vi.mocked(api.countProjectMemories).mockResolvedValue({ count });
  mount();
  expect(await screen.findByText(`${count} memories`)).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /^Project memories/ })).toHaveAttribute("href", "/ws/projects/project/memories");
  expect(api.listProjectMemories).not.toHaveBeenCalled();
});
it("keeps navigation available when the count cannot load", async () => {
  vi.mocked(api.countProjectMemories).mockRejectedValue(new Error("Unavailable"));
  mount();
  expect(await screen.findByText("Unable to load memory count")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /^Project memories/ })).toHaveAttribute("href", "/ws/projects/project/memories");
});
it.each(["Use the signed-in browser", ""])("links the project preview to the memory page: %s", (preview) => {
  mount(preview);
  const link = screen.getByRole("link", { name: "Open memories for Example" });
  expect(link).toHaveTextContent(preview || "None");
  expect(link).toHaveAttribute("href", "/ws/projects/project/memories");
  expect(api.listProjectMemories).not.toHaveBeenCalled();
  expect(api.countProjectMemories).not.toHaveBeenCalled();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});
