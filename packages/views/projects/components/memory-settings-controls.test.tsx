import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@multica/core/i18n/react";
import { api } from "@multica/core/api";
import type { Workspace } from "@multica/core/types";
import enSettings from "../../locales/en/settings.json";
import { MemoryAutoExtractionSwitch, ClearWorkspaceMemoriesButton } from "./memory-settings-controls";

const runtime = { id: "runtime-1", workspace_id: "ws", name: "Machine A", custom_name: null, runtime_mode: "local" as const, provider: "codex", status: "online" as const, daemon_id: null, launch_header: "", device_info: "", metadata: {}, owner_id: null, visibility: "private" as const, shared_with: [], profile_id: null, max_concurrent_tasks: null, last_seen_at: null, created_at: "", updated_at: "" };
vi.mock("@multica/core/api", () => ({ api: { updateWorkspace: vi.fn(), clearWorkspaceMemories: vi.fn(), listRuntimes: vi.fn() } }));
vi.mock("@multica/core/hooks", () => ({ useWorkspaceId: () => "ws" }));
vi.mock("sonner", () => ({ toast: { success: vi.fn() } }));
const workspace: Workspace = { id: "ws", name: "Team", slug: "team", settings: { other: true }, description: null, context: null, repos: [], issue_prefix: "TM", avatar_url: null, created_at: "", updated_at: "" };
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.listRuntimes).mockResolvedValue([runtime]);
});
function mount(canManage = true, settings = workspace.settings) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(<QueryClientProvider client={client}><I18nProvider locale="en" resources={{ en: { settings: enSettings } }}><MemoryAutoExtractionSwitch workspace={{ ...workspace, settings }} canManage={canManage} /><ClearWorkspaceMemoriesButton workspace={{ ...workspace, settings }} canManage={canManage} /></I18nProvider></QueryClientProvider>);
  return client;
}
it("defaults to disabled and keeps the switch off until a runtime is chosen", async () => {
  mount();
  const toggle = screen.getByRole("switch", { name: "Automatically extract memories" });
  expect(toggle).not.toBeChecked();
  expect(toggle).toHaveAttribute("aria-disabled", "true");
  expect(api.updateWorkspace).not.toHaveBeenCalled();
});
it("enables memory and records the selected runtime", async () => {
  vi.mocked(api.updateWorkspace).mockResolvedValue({ ...workspace, settings: { other: true, project_memory_enabled: true, memory_manager_runtime_id: "runtime-1" } });
  mount(true, { other: true, project_memory_enabled: false });
  await waitFor(() => expect(screen.getByRole("combobox", { name: "Execution runtime" })).toHaveDisplayValue("Off"));
  await waitFor(() => expect(screen.getByRole("option", { name: "Machine A", hidden: true })).toBeInTheDocument());
  fireEvent.change(screen.getByRole("combobox", { name: "Execution runtime" }), { target: { value: "runtime-1" } });
  await waitFor(() => expect(api.updateWorkspace).toHaveBeenCalledWith("ws", {
    settings: { other: true, memory_manager_runtime_id: "runtime-1", project_memory_enabled: true },
  }));
});
it("preserves disabled and read-only states", () => {
  mount(false, { project_memory_enabled: false });
  expect(screen.getByRole("switch")).not.toBeChecked();
  expect(screen.getByRole("switch")).toHaveAttribute("aria-disabled", "true");
  fireEvent.click(screen.getByRole("switch"));
  expect(api.updateWorkspace).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "Clear all memories" })).toBeDisabled();
});
it("requires two confirmations, waits for success, and invalidates project memories", async () => {
  let finish!: () => void;
  vi.mocked(api.clearWorkspaceMemories).mockImplementation(() => new Promise<void>((resolve) => { finish = resolve; }));
  const client = mount();
  const invalidate = vi.spyOn(client, "invalidateQueries");
  fireEvent.click(screen.getByRole("button", { name: "Clear all memories" }));
  expect(screen.getByRole("alertdialog", { name: "Clear all memories?" })).toHaveTextContent("Team");
  expect(api.clearWorkspaceMemories).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Continue" }));
  const final = await screen.findByRole("alertdialog", { name: "Confirm clearing all memories" });
  expect(final).toHaveTextContent("permanently deleted");
  expect(api.clearWorkspaceMemories).not.toHaveBeenCalled();
  fireEvent.click(within(final).getByRole("button", { name: "Clear all memories" }));
  await waitFor(() => expect(api.clearWorkspaceMemories).toHaveBeenCalledExactlyOnceWith("ws"));
  expect(within(final).getByRole("button", { name: "Clearing..." })).toBeDisabled();
  finish();
  await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ["projects", "ws"] });
});
it.each([1, 2])("cancels confirmation %i and restarts from the first confirmation", async (step) => {
  mount();
  fireEvent.click(screen.getByRole("button", { name: "Clear all memories" }));
  if (step === 2) fireEvent.click(screen.getByRole("button", { name: "Continue" }));
  const dialog = await screen.findByRole("alertdialog", { name: step === 1 ? "Clear all memories?" : "Confirm clearing all memories" });
  fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
  expect(api.clearWorkspaceMemories).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Clear all memories" }));
  expect(screen.getByRole("alertdialog", { name: "Clear all memories?" })).toBeInTheDocument();
});
it("retains the final confirmation after failure and supports retry", async () => {
  vi.mocked(api.clearWorkspaceMemories).mockRejectedValueOnce(new Error("failed")).mockResolvedValueOnce(undefined);
  mount();
  fireEvent.click(screen.getByRole("button", { name: "Clear all memories" }));
  fireEvent.click(screen.getByRole("button", { name: "Continue" }));
  fireEvent.click(await screen.findByRole("button", { name: "Clear all memories" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Unable to clear memories");
  expect(screen.getByRole("alertdialog", { name: "Confirm clearing all memories" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Clear all memories" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
});
it("defaults to three idle hours and saves the selected duration", async () => {
  vi.mocked(api.updateWorkspace).mockResolvedValue({ ...workspace, settings: { other: true, memory_idle_hours: 6 } });
  mount();
  const select = screen.getByRole("combobox", { name: "Review after idle" });
  expect(select).toHaveValue("3");
  fireEvent.change(select, { target: { value: "6" } });
  await waitFor(() => expect(api.updateWorkspace).toHaveBeenCalledWith("ws", { settings: { other: true, memory_idle_hours: 6 } }));
});
