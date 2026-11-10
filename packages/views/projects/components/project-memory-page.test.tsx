import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@multica/core/i18n/react";
import { api } from "@multica/core/api";
import enProjects from "../../locales/en/projects.json";
import enCommon from "../../locales/en/common.json";
import { ProjectMemoryPage } from "./project-memory-page";

vi.mock("@multica/core/hooks", () => ({ useWorkspaceId: () => "ws" }));
vi.mock("@multica/core/paths", () => ({ useWorkspacePaths: () => ({ agentDetail: (id: string) => `/ws/agents/${id}`, projects: () => "/ws/projects", projectDetail: (id: string) => `/ws/projects/${id}` }) }));
vi.mock("../../navigation", () => ({ AppLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a> }));
vi.mock("@multica/core/api", () => ({ api: { getProject: vi.fn(), countProjectMemories: vi.fn(), listProjectMemories: vi.fn(), saveProjectMemory: vi.fn(), deleteProjectMemory: vi.fn(), requestProjectMemory: vi.fn() } }));
const entry = { id: "m", key: "browser", title: "Browser testing", summary: "Use authenticated browser", content: "Use MCP", revision: 3, state: "active", applicability: "testing", keywords: "browser", curated: true, sources: [], updated_at: "" };
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.getProject).mockResolvedValue({ id: "project", title: "Example" } as Awaited<ReturnType<typeof api.getProject>>);
  vi.mocked(api.listProjectMemories).mockResolvedValue({ entries: [entry as Awaited<ReturnType<typeof api.listProjectMemories>>["entries"][number]], revision: 3, jobs: [], manager_id: "manager", has_more: false });
});
function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(<QueryClientProvider client={client}><I18nProvider locale="en" resources={{ en: { projects: enProjects, common: enCommon } }}><ProjectMemoryPage projectId="project" /></I18nProvider></QueryClientProvider>);
}
it("edits with the loaded revision and preserves the draft on conflict", async () => {
  vi.mocked(api.saveProjectMemory).mockRejectedValue(new Error("Memory changed; reload"));
  mount();
  fireEvent.click(await screen.findByRole("button", { name: "Edit memory" }));
  fireEvent.change(screen.getByLabelText("Content"), { target: { value: "Use the signed-in MCP browser" } });
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(api.saveProjectMemory).toHaveBeenCalledWith("project", expect.objectContaining({ expected_revision: 3, content: "Use the signed-in MCP browser" }), "m"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Memory changed; reload");
  expect(screen.getByLabelText("Content")).toHaveValue("Use the signed-in MCP browser");
});
it("requires deletion confirmation and awaits the server", async () => {
  let complete!: () => void;
  vi.mocked(api.deleteProjectMemory).mockImplementation(() => new Promise<void>((resolve) => { complete = resolve; }));
  mount();fireEvent.click(await screen.findByRole("button", { name: "Edit memory" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  expect(api.deleteProjectMemory).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Confirm deletion" }));
  await waitFor(() => expect(api.deleteProjectMemory).toHaveBeenCalledWith("project", "m", 3));
  expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  complete();await waitFor(() => expect(screen.queryByLabelText("Content")).not.toBeInTheDocument());
});
it("shows the manager and queues an explicit memory request", async () => {
  vi.mocked(api.requestProjectMemory).mockResolvedValue({ id: "job", state: "pending", task_id: null, created_at: "", error: "" });
  mount();expect(await screen.findByRole("link", { name: "Memory Manager" })).toHaveAttribute("href", "/ws/agents/manager");
  fireEvent.change(screen.getByLabelText("What should the memory manager remember or update?"), { target: { value: "Remember the validated database lookup procedure" } });
  fireEvent.click(screen.getByRole("button", { name: "Request memory update" }));
  await waitFor(() => expect(api.requestProjectMemory).toHaveBeenCalledWith("project", "Remember the validated database lookup procedure"));
  expect(await screen.findByText("Request queued")).toBeInTheDocument();
});

it("shows full memory content immediately and edits on the memory page", async () => {
  mount();
  expect(await screen.findByText("Use MCP")).toBeInTheDocument();
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Edit memory" }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.getByLabelText("Title").tagName).toBe("INPUT");
  expect(screen.queryByLabelText("Summary")).not.toBeInTheDocument();
  expect(screen.queryByLabelText("Keywords")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(screen.getByText("Use MCP")).toBeInTheDocument();
});

it("supports a direct page visit and links back to the project", async () => {
  mount();
  expect(await screen.findByText("Use MCP")).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "Project memories", level: 1 })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Example" })).toHaveAttribute("href", "/ws/projects/project");
  expect(screen.getByRole("link", { name: "Projects" })).toHaveAttribute("href", "/ws/projects");
});
it("shows a project load error before requesting memories", async () => {
  vi.mocked(api.getProject).mockRejectedValue(new Error("Project unavailable"));
  mount();
  expect(await screen.findByRole("alert")).toHaveTextContent("Project unavailable");
  expect(api.listProjectMemories).not.toHaveBeenCalled();
});
