import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@multica/core/i18n/react";
import { api } from "@multica/core/api";
import { AgentTaskSchema } from "@multica/core/api/schemas";
import enProjects from "../../locales/en/projects.json";
import enCommon from "../../locales/en/common.json";
import enSettings from "../../locales/en/settings.json";
import { ProjectMemoryPage, SharedMemoryPage } from "./project-memory-page";

vi.mock("@multica/core/hooks", () => ({ useWorkspaceId: () => "ws" }));
vi.mock("@multica/core/permissions", () => ({ useCurrentMember: () => ({ role: "admin" }) }));
vi.mock("@multica/core/paths", () => ({ useCurrentWorkspace: () => ({ id: "ws", name: "Team", settings: {} }), useWorkspacePaths: () => ({ memories: () => "/ws/memories", projectMemories: (id: string) => `/ws/projects/${id}/memories`, agentDetail: (id: string) => `/ws/agents/${id}`, projects: () => "/ws/projects", projectDetail: (id: string) => `/ws/projects/${id}` }) }));
vi.mock("../../common/task-transcript", () => ({ buildTimeline: (messages: unknown[]) => messages, AgentTranscriptDialog: ({ task, items }: { task: { id: string }; items: unknown[] }) => <div role="dialog">Run {task.id} · {items.length} steps</div> }));
vi.mock("../../navigation", () => ({ useNavigation: () => ({ searchParams: new URLSearchParams() }), AppLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a> }));
vi.mock("@multica/core/api", () => ({ api: { listTaskMessages: vi.fn(), retryMemoryJob: vi.fn(), listProjects: vi.fn(), countSharedMemories: vi.fn(), updateWorkspace: vi.fn(), clearWorkspaceMemories: vi.fn(), listSharedMemories: vi.fn(), saveSharedMemory: vi.fn(), deleteSharedMemory: vi.fn(), requestSharedMemory: vi.fn(), getProject: vi.fn(), countProjectMemories: vi.fn(), listProjectMemories: vi.fn(), saveProjectMemory: vi.fn(), deleteProjectMemory: vi.fn(), requestProjectMemory: vi.fn() } }));
const entry = { id: "m", key: "browser", title: "Browser testing", summary: "Use authenticated browser", content: "Use MCP", revision: 3, state: "active", applicability: "testing", keywords: "browser", curated: true, sources: [], updated_at: "" };
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.listProjects).mockResolvedValue({ projects: [{ id: "project", title: "Example" }], total: 1 } as Awaited<ReturnType<typeof api.listProjects>>);
  vi.mocked(api.countSharedMemories).mockResolvedValue({ count: 0 });
  vi.mocked(api.countProjectMemories).mockResolvedValue({ count: 1 });
  vi.mocked(api.listSharedMemories).mockResolvedValue({ entries: [], revision: 0, jobs: [], manager_id: "manager", has_more: false });
  vi.mocked(api.getProject).mockResolvedValue({ id: "project", title: "Example" } as Awaited<ReturnType<typeof api.getProject>>);
  vi.mocked(api.listProjectMemories).mockResolvedValue({ entries: [entry as Awaited<ReturnType<typeof api.listProjectMemories>>["entries"][number]], revision: 3, jobs: [], manager_id: "manager", has_more: false });
});
function mount(shared = false) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(<QueryClientProvider client={client}><I18nProvider locale="en" resources={{ en: { projects: enProjects, common: enCommon, settings: enSettings } }}>{shared ? <SharedMemoryPage /> : <ProjectMemoryPage projectId="project" />}</I18nProvider></QueryClientProvider>);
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
  vi.mocked(api.requestProjectMemory).mockResolvedValue({ id: "job", state: "pending", available_at: "", source_title: "", task_id: null, created_at: "", error: "" });
  mount();expect(await screen.findByRole("link", { name: "Memory Manager" })).toHaveAttribute("href", "/ws/agents/manager");
  fireEvent.click(screen.getByRole("button", { name: "Add memory" }));
  fireEvent.change(screen.getByLabelText("Content"), { target: { value: "Remember the validated database lookup procedure" } });
  fireEvent.click(screen.getByRole("button", { name: "Submit to Memory Manager" }));
  await waitFor(() => expect(api.requestProjectMemory).toHaveBeenCalledWith("project", "Remember the validated database lookup procedure"));
  expect(await screen.findByText("Request queued")).toBeInTheDocument();
});

it("queues refinement for the existing project memory and opens review history", async () => {
  vi.mocked(api.requestProjectMemory).mockResolvedValue({ id: "refine-job", state: "pending", available_at: "", source_title: "", task_id: null, created_at: "", error: "" });
  mount();
  const card = await screen.findByRole("article", { name: "Browser testing" });
  fireEvent.click(within(card).getByRole("button", { name: "Refine memory" }));
  await waitFor(() => expect(api.requestProjectMemory).toHaveBeenCalledWith("project", expect.stringContaining("memory ID m")));
  expect(api.requestProjectMemory).toHaveBeenCalledWith("project", expect.stringContaining("create no new entry"));
  expect(within(card).getByRole("button", { name: "Refine memory" })).toBeDisabled();
  expect(await screen.findByRole("button", { name: "Review history" })).toHaveAttribute("aria-expanded", "true");
  expect(api.saveProjectMemory).not.toHaveBeenCalled();
});

it("refines a shared memory in its shared scope", async () => {
  vi.mocked(api.listSharedMemories).mockResolvedValue({ entries: [{ ...entry, id: "shared", title: "Shared browser", scope: "workspace" } as Awaited<ReturnType<typeof api.listSharedMemories>>["entries"][number]], revision: 1, jobs: [], manager_id: "manager", has_more: false });
  vi.mocked(api.requestSharedMemory).mockResolvedValue({ id: "shared-refine", state: "pending", available_at: "", source_title: "", task_id: null, created_at: "", error: "" });
  mount(true);
  fireEvent.click(within(await screen.findByRole("article", { name: "Shared browser" })).getByRole("button", { name: "Refine memory" }));
  await waitFor(() => expect(api.requestSharedMemory).toHaveBeenCalledWith("ws", expect.stringContaining("memory ID shared")));
  expect(api.requestProjectMemory).not.toHaveBeenCalled();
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
  expect(screen.getByRole("heading", { name: "Memories", level: 1 })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /Example/ })).toHaveAttribute("href", "/ws/projects/project/memories");
  expect(screen.getByRole("link", { name: /All memories/ })).toHaveAttribute("href", "/ws/memories");
});
it("shows a project load error before requesting memories", async () => {
  vi.mocked(api.getProject).mockRejectedValue(new Error("Project unavailable"));
  mount();
  expect(await screen.findByRole("alert")).toHaveTextContent("Project unavailable");
  expect(api.listProjectMemories).not.toHaveBeenCalled();
});

it("shows both scopes on the all memories page and edits the shared scope", async () => {
  vi.mocked(api.listSharedMemories).mockResolvedValue({ entries: [{ ...entry, id: "shared", title: "Shared browser", content: "Shared full procedure", state: "active" }], revision: 1, jobs: [], manager_id: null, has_more: false });
  vi.mocked(api.saveSharedMemory).mockResolvedValue({ ...entry, state: "active" });
  vi.mocked(api.countSharedMemories).mockResolvedValue({ count: 1 });
  mount(true);
  expect(await screen.findByText("Shared full procedure")).toBeInTheDocument();
  const card = screen.getByRole("article", { name: "Shared browser" });
  fireEvent.click(within(card).getByRole("button", { name: "Edit memory" }));
  fireEvent.change(within(card).getByLabelText("Content"), { target: { value: "Updated shared procedure" } });
  fireEvent.click(within(card).getByRole("button", { name: "Save" }));
  await waitFor(() => expect(api.saveSharedMemory).toHaveBeenCalledWith("ws", expect.objectContaining({ content: "Updated shared procedure" }), "shared"));
  expect(api.saveProjectMemory).not.toHaveBeenCalled();
});
it("queues shared requests without requiring a project", async () => {
  vi.mocked(api.requestSharedMemory).mockResolvedValue({ id: "job", state: "pending", available_at: "", source_title: "", task_id: null, created_at: "", error: "" });
  mount(true);
  expect(await screen.findByRole("heading", { name: "All memories" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Add memory" }));
  fireEvent.change(screen.getByLabelText("Content"), { target: { value: "All projects use MCP for testing" } });
  fireEvent.click(screen.getByRole("button", { name: "Submit to Memory Manager" }));
  await waitFor(() => expect(api.requestSharedMemory).toHaveBeenCalledWith("ws", "All projects use MCP for testing"));
  expect(api.getProject).not.toHaveBeenCalled();
  expect(api.requestProjectMemory).not.toHaveBeenCalled();
});

it.each([false, true])("adds memory directly to the selected scope (shared=%s)", async (shared) => {
  const save = shared ? api.saveSharedMemory : api.saveProjectMemory;
  vi.mocked(save).mockResolvedValue({ ...entry, state: "active" });
  mount(shared);
  await screen.findByRole("link", { name: /Example\s*1/ });
  fireEvent.click(screen.getByRole("button", { name: "Add memory" }));
  expect(screen.getByRole("button", { name: "Add directly" })).toBeDisabled();
  fireEvent.change(screen.getByLabelText("Content"), { target: { value: "Browser testing\nUse the authenticated MCP browser." } });
  fireEvent.click(screen.getByRole("button", { name: "Add directly" }));
  await waitFor(() => expect(save).toHaveBeenCalledWith(shared ? "ws" : "project", expect.objectContaining({ title: "Browser testing", content: "Browser testing\nUse the authenticated MCP browser.", state: "active", expected_revision: 0, applicability: "" }), undefined));
  expect(await screen.findByRole("status")).toHaveTextContent("Memory added");
  expect(screen.getByLabelText("Content")).toHaveValue("");
  expect(api.requestSharedMemory).not.toHaveBeenCalled();
  expect(api.requestProjectMemory).not.toHaveBeenCalled();
  expect(shared ? api.saveProjectMemory : api.saveSharedMemory).not.toHaveBeenCalled();
});

it("preserves direct additions after failure and blocks both actions while saving", async () => {
  let reject!: (error: Error) => void;
  vi.mocked(api.saveSharedMemory).mockImplementationOnce(() => new Promise((_, fail) => { reject = fail; }));
  mount(true);
  fireEvent.click(screen.getByRole("button", { name: "Add memory" }));
  fireEvent.change(screen.getByLabelText("Content"), { target: { value: "Use the signed-in browser" } });
  fireEvent.click(screen.getByRole("button", { name: "Add directly" }));
  await waitFor(() => expect(screen.getByLabelText("Save to")).toBeDisabled());
  expect(screen.getByRole("button", { name: "Add directly" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Submit to Memory Manager" })).toBeDisabled();
  reject(new Error("Save unavailable"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Save unavailable");
  expect(screen.getByLabelText("Content")).toHaveValue("Use the signed-in browser");
  vi.mocked(api.saveSharedMemory).mockResolvedValue({ ...entry, state: "active" });
  fireEvent.click(screen.getByRole("button", { name: "Add directly" }));
  expect(await screen.findByText("Memory added")).toBeInTheDocument();
  const calls = vi.mocked(api.saveSharedMemory).mock.calls;
  expect(calls).toHaveLength(2);
  expect(calls[1]?.[1].key).toBe(calls[0]?.[1].key);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

it("shows scope counts and links to the global and project views", async () => {
  vi.mocked(api.countSharedMemories).mockResolvedValue({ count: 2 });
  mount(true);
  expect(await screen.findByRole("link", { name: /All memories\s*3/ })).toHaveAttribute("href", "/ws/memories");
  expect(screen.getByRole("link", { name: /Global memories\s*2/ })).toHaveAttribute("href", "/ws/memories?scope=global");
  expect(screen.getByRole("link", { name: /Example\s*1/ })).toHaveAttribute("href", "/ws/projects/project/memories");
});

it("submits a project-scoped addition from the all memories page", async () => {
  mount(true);
  await screen.findByRole("link", { name: /Example\s*1/ });
  fireEvent.click(screen.getByRole("button", { name: "Add memory" }));
  fireEvent.change(screen.getByLabelText("Save to"), { target: { value: "project" } });
  fireEvent.change(screen.getByLabelText("Content"), { target: { value: "Remember this project procedure" } });
  fireEvent.click(screen.getByRole("button", { name: "Submit to Memory Manager" }));
  await waitFor(() => expect(api.requestProjectMemory).toHaveBeenCalledWith("project", "Remember this project procedure"));
  expect(api.requestSharedMemory).not.toHaveBeenCalled();
});

it("preserves an addition after failure and prevents submission to another scope while pending", async () => {
  let reject!: (error: Error) => void;
  vi.mocked(api.requestSharedMemory).mockImplementationOnce(() => new Promise((_, fail) => { reject = fail; }));
  mount(true);
  fireEvent.click(screen.getByRole("button", { name: "Add memory" }));
  fireEvent.change(screen.getByLabelText("Content"), { target: { value: "Remember browser testing" } });
  fireEvent.click(screen.getByRole("button", { name: "Submit to Memory Manager" }));
  await waitFor(() => expect(screen.getByLabelText("Save to")).toBeDisabled());
  reject(new Error("Manager unavailable"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Manager unavailable");
  expect(screen.getByLabelText("Content")).toHaveValue("Remember browser testing");
  expect(screen.getByLabelText("Save to")).not.toBeDisabled();
});

it("searches both scopes and paginates the selected project", async () => {
  vi.mocked(api.listProjectMemories).mockImplementation(async (_id, search, offset) => ({ entries: [{ ...entry, content: offset ? "Second page procedure" : `Procedure ${search}`, state: "active" }], revision: 3, jobs: [], manager_id: null, has_more: !offset }));
  mount();
  await screen.findByRole("button", { name: "Next" });
  fireEvent.click(screen.getByRole("button", { name: "Next" }));
  expect(await screen.findByText("Second page procedure")).toBeInTheDocument();
  expect(api.listProjectMemories).toHaveBeenCalledWith("project", "", 100);
  fireEvent.change(screen.getByLabelText("Search memories"), { target: { value: "database" } });
  expect(await screen.findByText("Procedure database")).toBeInTheDocument();
  expect(api.listProjectMemories).toHaveBeenCalledWith("project", "database", 0);
});

type Review = Awaited<ReturnType<typeof api.listSharedMemories>>["jobs"][number];
const review = (data: Partial<Review>): Review => ({ id: "review", state: "completed", task_id: "run", created_at: "2026-11-11T08:42:50Z", executed_at: "2026-11-12T05:38:00Z", available_at: "", error: "", source_kind: "chat", source_title: "Browser testing chat", run: { ...AgentTaskSchema.parse({ id: "run" }), status: "completed" }, ...data });

it("shows the previous and resulting content for a refined memory", async () => {
  vi.mocked(api.listProjectMemories).mockResolvedValue({ entries: [entry as Awaited<ReturnType<typeof api.listProjectMemories>>["entries"][number]], revision: 3, jobs: [review({ id: "refine-job", source_kind: "manual", source_title: "Refine memory: Browser testing", result_available: true, changes: [{ memory_id: "m", title: "Browser testing", action: "updated", before_title: "Browser testing", before_content: "Long procedure", after_content: "Use MCP" }] })], manager_id: "manager", has_more: false });
  mount();
  await screen.findByRole("button", { name: "Refine memory" });
  fireEvent.click(await screen.findByRole("button", { name: "Review history" }));
  fireEvent.click(await screen.findByText("View before and after"));
  expect(screen.getByText("Long procedure")).toBeInTheDocument();
  expect(screen.getAllByText("Use MCP")).toHaveLength(2);
});

it("shows one manager link for all scopes and displays actual changes", async () => {
  vi.mocked(api.listSharedMemories).mockResolvedValue({ entries: [], revision: 0, jobs: [review({ result_available: true, changes: [{ memory_id: "new", title: "Use the signed-in browser", action: "created" }] })], manager_id: "manager", has_more: false });
  mount(true);
  const history = await screen.findByRole("button", { name: "Review history" });
  expect(history).toHaveAttribute("aria-expanded", "false");
  expect(screen.queryByText("Memories added: 1")).not.toBeInTheDocument();
  fireEvent.click(history);
  expect(await screen.findByText("Memories added: 1")).toBeInTheDocument();
  expect(screen.getByText("Use the signed-in browser")).toBeInTheDocument();
  expect(screen.getByText("Chat · Browser testing chat")).toBeInTheDocument();
  expect(screen.getAllByRole("link", { name: "Memory Manager" })).toHaveLength(1);
  expect(document.querySelector('time[datetime="2026-11-12T05:38:00Z"]')).toBeInTheDocument();
  vi.mocked(api.listTaskMessages).mockResolvedValue([]);
  fireEvent.click(screen.getByRole("button", { name: "View run details" }));
  expect(await screen.findByRole("dialog")).toHaveTextContent("Run run");
  await waitFor(() => expect(api.listTaskMessages).toHaveBeenCalledWith("run"));
});

it("distinguishes a no-op review from an older result and explains retries", async () => {
  vi.mocked(api.listSharedMemories).mockResolvedValue({ entries: [], revision: 0, jobs: [
    review({ id: "noop", result_available: true, changes: [] }),
    review({ id: "old", result_available: false, result_text: "Reviewed the original browser instructions." }),
    review({ id: "failed", state: "failed", error: "Runtime disconnected" }),
  ], manager_id: "manager", has_more: false });
  vi.mocked(api.retryMemoryJob).mockResolvedValue(review({ id: "failed", state: "pending" }));
  mount(true);
  fireEvent.click(await screen.findByRole("button", { name: "Review history" }));
  expect(await screen.findByText("This content does not need to be saved as long-term memory.")).toBeInTheDocument();
  expect(screen.getByText("Reviewed the original browser instructions.")).toBeInTheDocument();
  expect(screen.getByText("Retry uses the original request and associated conversation content.")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Review this conversation again" }));
  await waitFor(() => expect(api.retryMemoryJob).toHaveBeenCalledWith("ws", "failed", undefined));
});

it("refreshes entries and counts when returning with a fresh cached page", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  const view = () => <QueryClientProvider client={client}><I18nProvider locale="en" resources={{ en: { projects: enProjects, common: enCommon, settings: enSettings } }}><SharedMemoryPage /></I18nProvider></QueryClientProvider>;
  const first = render(view());
  expect(await screen.findByText("Use MCP")).toBeInTheDocument();
  first.unmount();
  vi.mocked(api.listSharedMemories).mockResolvedValue({ entries: [{ ...entry, id: "new", content: "Newly extracted procedure", state: "active" }], revision: 1, jobs: [], manager_id: "manager", has_more: false });
  vi.mocked(api.countSharedMemories).mockResolvedValue({ count: 1 });
  render(view());
  expect(await screen.findByText("Newly extracted procedure")).toBeInTheDocument();
  await waitFor(() => expect(screen.getByRole("link", { name: /Global memories\s*1/ })).toBeInTheDocument());
});

it("combines scopes chronologically and retries in the originating project", async () => {
  vi.mocked(api.listSharedMemories).mockResolvedValue({ entries: [], revision: 0, jobs: [review({ id: "global-old", source_title: "Earlier global review" })], manager_id: "manager", has_more: false });
  vi.mocked(api.listProjectMemories).mockResolvedValue({ entries: [], revision: 0, jobs: [review({ id: "project-new", source_title: "Recent project review", executed_at: "2026-11-13T05:38:00Z", state: "failed", error: "Runtime unavailable" })], manager_id: "manager", has_more: false });
  vi.mocked(api.retryMemoryJob).mockResolvedValue(review({ id: "project-new", state: "pending" }));
  mount(true);
  await screen.findByText("No memories found");
  expect(screen.queryByText("Chat · Earlier global review")).not.toBeInTheDocument();
  expect(screen.getAllByRole("button", { name: "Review history" })).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Review history" }));
  const history = await screen.findByRole("region", { name: "Review history" });
  const rows = within(history).getAllByRole("listitem");
  expect(rows[0]).toHaveTextContent("Recent project review");
  expect(rows[0]).toHaveTextContent("Example");
  expect(rows[1]).toHaveTextContent("Earlier global review");
  fireEvent.click(within(history).getByRole("button", { name: "Review this conversation again" }));
  await waitFor(() => expect(api.retryMemoryJob).toHaveBeenCalledWith("ws", "project-new", "project"));
  fireEvent.click(screen.getByRole("button", { name: "Review history" }));
  expect(screen.queryByRole("region", { name: "Review history" })).not.toBeInTheDocument();
});
