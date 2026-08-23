import { queryOptions } from "@tanstack/react-query";
import { api } from "../api";

export const instanceAdminKeys = {
  all: ["instance-admin"] as const,
  overview: () => [...instanceAdminKeys.all, "overview"] as const,
  users: (search = "", offset = 0) => [...instanceAdminKeys.all, "users", search, offset] as const,
  workspaces: (search = "", offset = 0) => [...instanceAdminKeys.all, "workspaces", search, offset] as const,
  issues: (search = "", offset = 0) => [...instanceAdminKeys.all, "issues", search, offset] as const,
  agents: (search = "", offset = 0) => [...instanceAdminKeys.all, "agents", search, offset] as const,
  runtimes: (search = "", offset = 0) => [...instanceAdminKeys.all, "runtimes", search, offset] as const,
  admins: () => [...instanceAdminKeys.all, "admins"] as const,
};

export const instanceOverviewOptions = () => queryOptions({ queryKey: instanceAdminKeys.overview(), queryFn: () => api.getInstanceOverview() });
export const instanceUsersOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.users(search, offset), queryFn: () => api.listInstanceUsers(search, offset) });
export const instanceWorkspacesOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.workspaces(search, offset), queryFn: () => api.listInstanceWorkspaces(search, offset) });
export const instanceIssuesOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.issues(search, offset), queryFn: () => api.listInstanceIssues(search, offset) });
export const instanceAgentsOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.agents(search, offset), queryFn: () => api.listInstanceAgents(search, offset) });
export const instanceRuntimesOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.runtimes(search, offset), queryFn: () => api.listInstanceRuntimes(search, offset) });
export const instanceAdminsOptions = () => queryOptions({ queryKey: instanceAdminKeys.admins(), queryFn: () => api.listInstanceAdmins() });
