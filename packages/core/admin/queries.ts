import { queryOptions } from "@tanstack/react-query";
import { api } from "../api";
import type { InstanceIssueFilters } from "./types";

export const instanceAdminKeys = {
  all: ["instance-admin"] as const,
  overview: () => [...instanceAdminKeys.all, "overview"] as const,
  users: (search = "", offset = 0) => [...instanceAdminKeys.all, "users", search, offset] as const,
  workspaces: (search = "", offset = 0, limit = 100, sortBy = "", userId = "") => [...instanceAdminKeys.all, "workspaces", search, offset, limit, sortBy, userId] as const,
  issues: (filters: InstanceIssueFilters) => [...instanceAdminKeys.all, "issues", filters] as const,
  agents: (search = "", offset = 0, taskStatus = "") => [...instanceAdminKeys.all, "agents", search, offset, taskStatus] as const,
  runtimes: (search = "", offset = 0) => [...instanceAdminKeys.all, "runtimes", search, offset] as const,
  admins: () => [...instanceAdminKeys.all, "admins"] as const,
  dimension: (resource: string,id:string,children?:boolean) => [...instanceAdminKeys.all,"dimension",resource,id,children] as const,
  issueTasks: (issueId: string) => [...instanceAdminKeys.all, "issue-tasks", issueId] as const,
  issueTask: (issueId: string, taskId: string) => [...instanceAdminKeys.all, "issue-task", issueId, taskId] as const,
};

export const instanceOverviewOptions = () => queryOptions({ queryKey: instanceAdminKeys.overview(), queryFn: () => api.getInstanceOverview() });
export const instanceUsersOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.users(search, offset), queryFn: () => api.listInstanceUsers(search, offset) });
export const instanceWorkspacesOptions = (search = "", offset = 0, limit = 100, sortBy: "" | "issues" | "tokens" = "", userId = "") => queryOptions({ queryKey: instanceAdminKeys.workspaces(search, offset, limit, sortBy, userId), queryFn: () => api.listInstanceWorkspaces(search, offset, limit, sortBy, userId) });
export const instanceIssuesOptions = (filters: InstanceIssueFilters = {}) => queryOptions({ queryKey: instanceAdminKeys.issues(filters), queryFn: () => api.listInstanceIssues(filters) });
export const instanceAgentsOptions = (search = "", offset = 0, taskStatus = "") => queryOptions({ queryKey: instanceAdminKeys.agents(search, offset, taskStatus), queryFn: () => api.listInstanceAgents(search, offset, taskStatus) });
export const instanceRuntimesOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.runtimes(search, offset), queryFn: () => api.listInstanceRuntimes(search, offset) });
export const instanceAdminsOptions = () => queryOptions({ queryKey: instanceAdminKeys.admins(), queryFn: () => api.listInstanceAdmins() });
export const instanceDimensionOptions = (resource:"users"|"workspaces"|"issues"|"agents"|"runtimes",id:string,options?:{include_child_issues?:boolean}) => queryOptions({queryKey:instanceAdminKeys.dimension(resource,id,options?.include_child_issues),queryFn:()=>api.getInstanceAdminDimension(resource,id,options)});
export const instanceIssueTasksOptions = (issueId: string) => queryOptions({ queryKey: instanceAdminKeys.issueTasks(issueId), queryFn: () => api.listInstanceIssueTasks(issueId) });
export const instanceIssueTaskOptions = (issueId: string, taskId: string) => queryOptions({ queryKey: instanceAdminKeys.issueTask(issueId, taskId), queryFn: () => api.getInstanceIssueTask(issueId, taskId) });

/** Toggle a workspace's `default_visible` flag. The mutation invalidates the
 * workspaces list and the issues list so the admin issue surface reseeds its
 * workspace filter on next mount. */
export const setInstanceWorkspaceDefaultVisibleOptions = () => ({
  mutationFn: ({ workspaceId, defaultVisible }: { workspaceId: string; defaultVisible: boolean }) =>
    api.setInstanceWorkspaceDefaultVisible(workspaceId, defaultVisible),
});
