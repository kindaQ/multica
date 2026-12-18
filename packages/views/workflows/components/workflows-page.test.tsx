import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nProvider } from "@multica/core/i18n/react";
import type { WorkflowRelease } from "@multica/core/workflows";
import { WorkspaceSlugProvider } from "@multica/core/paths";
import { NavigationProvider } from "../../navigation";
import en from "../../locales/en/workflows.json";
import { WorkflowsPage } from "./workflows-page";

const { list, get, resources, file, workspace } = vi.hoisted(() => ({ list: vi.fn(), get: vi.fn(), resources: vi.fn(), file: vi.fn(), workspace: {id: "one"} }));
vi.mock("@multica/core/api", () => ({ api: {listWorkflowReleases: list, getWorkflowRelease: get, getWorkflowStageResources: resources, getWorkflowReleaseFile: file} }));
vi.mock("@multica/core/hooks", () => ({useWorkspaceId: () => workspace.id}));

const release: WorkflowRelease = {
  id: "active", name: "Delivery", version: "1", enabled: true, content_hash: "hash", created_at: "", files: ["context.md"],
  definition: {api_version: "multica/v1", name: "Delivery", version: "1", entry: "intake", roles: ["brain", "developer", "planner"], variables: {flow: ["simple", "normal"]}, defaults: {flow: "simple"}, stages: {
    intake: {title: "Classify", role: "brain", skills: [], transitions: [{outcome: "completed", when: {flow: "simple"}, next: "develop"}, {outcome: "completed", when: {flow: "normal"}, next: "plan"}]},
    develop: {title: "Implement", role: "developer", skills: ["develop.md"], updates: ["flow"], max_visits: 3, notify: false, transitions: [{outcome: "completed", next: "$done"}]},
    plan: {title: "Plan", role: "planner", skills: [], transitions: [{outcome: "completed", next: "$done"}]},
  }},
};
function page() {
  const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
  return render(<I18nProvider locale="en" resources={{en: {workflows: en}}}><QueryClientProvider client={client}><WorkspaceSlugProvider slug="test"><NavigationProvider value={{push: vi.fn(), replace: vi.fn(), back: vi.fn(), pathname: "/test/workflows", searchParams: new URLSearchParams(), hash: "", getShareableUrl: p => p}}><WorkflowsPage /></NavigationProvider></WorkspaceSlugProvider></QueryClientProvider></I18nProvider>);
}
beforeEach(() => {
  vi.clearAllMocks(); workspace.id = "one";
  list.mockResolvedValue([{id: "draft", name: "Delivery", version: "2", enabled: false}, {id: "active", name: "Delivery", version: "1", enabled: true}]);
  resources.mockResolvedValue({role: "developer", context_file: "context.md", role_file: "roles/developer.md", agents: [{id: "dev", name: "Developer", squad_id: "squad", squad_name: "Delivery"}], skills: [{name: "develop", path: "skills/develop/SKILL.md", files: ["skills/develop/references/testing.md"], workspace_skill_id: "skill"}]});
  file.mockImplementation(async (id: string, path: string) => ({path, content: `Instructions ${id}: ${path}`}));
  get.mockImplementation(async (id: string) => ({...release, id, enabled: id === "active", version: id === "active" ? "1" : "2"}));
});

describe("workflow viewer", () => {
  // Pure topology and parsing matrices live in core/workflows/*.test.ts.
  it("opens the enabled version and exposes stage configuration and linked transitions", async () => {
    page();
    const canvas = await screen.findByRole("region", {name: "Workflow graph"});
    expect(get).toHaveBeenCalledWith("active");
    fireEvent.click(within(canvas).getByRole("button", {name: /Implement/}));
    expect(screen.getByRole("heading", {name: "Implement"})).toBeVisible();
    expect(screen.getByText("develop.md")).toBeVisible();
    expect(screen.getByText("Maximum visits").nextElementSibling).toHaveTextContent("3");
    fireEvent.click(within(screen.getByRole("complementary")).getByRole("button", {name: "End"}));
    expect(screen.getByRole("heading", {name: "End"})).toBeVisible();
    fireEvent.click(screen.getByRole("button", {name: "Zoom out"}));
    expect(screen.getByText("90%")).toBeVisible();
  });
  it("switches releases and previews selected variable paths", async () => {
    const user = userEvent.setup(); page();
    await screen.findByRole("region", {name: "Workflow graph"});
    await user.click(screen.getByRole("combobox", {name: "Select a version"}));
    await user.click(await screen.findByRole("option", {name: "Delivery · 2"}));
    await waitFor(() => expect(get).toHaveBeenCalledWith("draft"));
    await user.click(screen.getByRole("combobox", {name: "flow"}));
    await user.click(await screen.findByRole("option", {name: "normal"}));
    const canvas = screen.getByRole("region", {name: "Workflow graph"});
    expect(within(canvas).queryByRole("button", {name: /Implement/})).toBeNull();
    expect(within(canvas).getByRole("button", {name: /Plan/})).toBeVisible();
    expect(screen.getByText(en.filter_hint)).toBeVisible();
  });
  it("shows list failures as errors and recovers through retry", async () => {
    list.mockRejectedValueOnce(new Error("unavailable")); page();
    expect(await screen.findByRole("alert")).toHaveTextContent(en.load_error);
    expect(screen.queryByText(en.empty.title)).toBeNull();
    fireEvent.click(screen.getByRole("button", {name: "Retry"}));
    expect(await screen.findByRole("region", {name: "Workflow graph"})).toBeVisible();
  });
  it("keeps version selection available after a detail failure", async () => {
    get.mockRejectedValueOnce(new Error("unavailable")); page();
    expect(await screen.findByRole("alert")).toHaveTextContent(en.load_error);
    expect(screen.getByRole("combobox", {name: "Select a version"})).toBeVisible();
    fireEvent.click(screen.getByRole("button", {name: "Retry"}));
    expect(await screen.findByRole("region", {name: "Workflow graph"})).toBeVisible();
  });
});

it("loads node instructions lazily, opens references and links current configuration", async () => {
  page();
  const canvas = await screen.findByRole("region", {name: "Workflow graph"});
  expect(resources).not.toHaveBeenCalled();
  fireEvent.click(within(canvas).getByRole("button", {name: /Implement/}));
  fireEvent.click(screen.getByRole("button", {name: en.resources.open}));
  const dialog = await screen.findByRole("dialog");
  expect(await within(dialog).findByText("Instructions active: roles/developer.md")).toBeVisible();
  expect(resources).toHaveBeenCalledWith("active", "develop");
  expect(within(dialog).getByRole("link", {name: "Developer · Delivery"})).toHaveAttribute("href", "/test/agents/dev?view=instructions");
  expect(within(dialog).getByRole("link", {name: en.resources.skill_config})).toHaveAttribute("href", "/test/skills/skill");
  expect(file).toHaveBeenCalledTimes(1);
  file.mockRejectedValueOnce(new Error("unavailable"));
  fireEvent.click(within(dialog).getByRole("button", {name: "references/testing.md"}));
  expect(await within(dialog).findByRole("alert")).toHaveTextContent(en.resources.load_error);
  fireEvent.click(within(dialog).getByRole("button", {name: "Retry"}));
  expect(await within(dialog).findByText("Instructions active: skills/develop/references/testing.md")).toBeVisible();
  fireEvent.click(within(dialog).getByRole("button", {name: en.resources.source}));
  expect(within(dialog).getByRole("textbox")).toHaveValue("Instructions active: skills/develop/references/testing.md");
});

it("switches release instruction snapshots without retaining the previous file selection", async () => {
  const user = userEvent.setup(); page();
  await screen.findByRole("region", {name: "Workflow graph"});
  await user.click(screen.getByRole("button", {name: en.resources.open}));
  expect(await screen.findByText("Instructions active: roles/developer.md")).toBeVisible();
  await user.click(screen.getByRole("button", {name: "references/testing.md"}));
  expect(await screen.findByText("Instructions active: skills/develop/references/testing.md")).toBeVisible();
  await user.keyboard("{Escape}");
  await user.click(screen.getByRole("combobox", {name: "Select a version"}));
  await user.click(await screen.findByRole("option", {name: "Delivery · 2"}));
  await waitFor(() => expect(get).toHaveBeenCalledWith("draft"));
  await user.click(screen.getByRole("button", {name: en.resources.open}));
  expect(await screen.findByText("Instructions draft: roles/developer.md")).toBeVisible();
  expect(file).not.toHaveBeenCalledWith("draft", "skills/develop/references/testing.md");
});
