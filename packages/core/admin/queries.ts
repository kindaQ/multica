import { queryOptions } from "@tanstack/react-query";
import { api } from "../api";
import type { InstanceAdminTaskFilters } from "./types";

export const instanceAdminKeys = {
  all: ["instance-admin"] as const,
  overview: () => [...instanceAdminKeys.all, "overview"] as const,
  users: (search = "", offset = 0) => [...instanceAdminKeys.all, "users", search, offset] as const,
  workspaces: (search = "", offset = 0) => [...instanceAdminKeys.all, "workspaces", search, offset] as const,
  issues: (search = "", offset = 0, workspaceId="", status="") => [...instanceAdminKeys.all, "issues", search, offset,workspaceId,status] as const,
  agents: (search = "", offset = 0) => [...instanceAdminKeys.all, "agents", search, offset] as const,
  runtimes: (search = "", offset = 0) => [...instanceAdminKeys.all, "runtimes", search, offset] as const,
  admins: () => [...instanceAdminKeys.all, "admins"] as const,
  tasks: (filters: InstanceAdminTaskFilters) => [...instanceAdminKeys.all, "tasks", filters] as const,
  task: (id: string) => [...instanceAdminKeys.all, "task", id] as const,
  dimension: (resource: string,id:string,mode?:string,children?:boolean) => [...instanceAdminKeys.all,"dimension",resource,id,mode,children] as const,
};

export const instanceOverviewOptions = () => queryOptions({ queryKey: instanceAdminKeys.overview(), queryFn: () => api.getInstanceOverview() });
export const instanceUsersOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.users(search, offset), queryFn: () => api.listInstanceUsers(search, offset) });
export const instanceWorkspacesOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.workspaces(search, offset), queryFn: () => api.listInstanceWorkspaces(search, offset) });
export const instanceIssuesOptions = (search = "", offset = 0,workspaceId="",status="") => queryOptions({ queryKey: instanceAdminKeys.issues(search, offset,workspaceId,status), queryFn: () => api.listInstanceIssues(search, offset,workspaceId,status) });
export const instanceAgentsOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.agents(search, offset), queryFn: () => api.listInstanceAgents(search, offset) });
export const instanceRuntimesOptions = (search = "", offset = 0) => queryOptions({ queryKey: instanceAdminKeys.runtimes(search, offset), queryFn: () => api.listInstanceRuntimes(search, offset) });
export const instanceAdminsOptions = () => queryOptions({ queryKey: instanceAdminKeys.admins(), queryFn: () => api.listInstanceAdmins() });
export const instanceTasksOptions = (filters: InstanceAdminTaskFilters) => queryOptions({ queryKey: instanceAdminKeys.tasks(filters), queryFn: () => api.listInstanceAdminTasks(filters) });
export const instanceTaskOptions = (id:string) => queryOptions({ queryKey: instanceAdminKeys.task(id), queryFn: () => api.getInstanceAdminTask(id) });
export const instanceDimensionOptions = (resource:"users"|"workspaces"|"issues"|"agents"|"runtimes",id:string,options?:{mode?:"owner"|"initiated";include_child_issues?:boolean}) => queryOptions({queryKey:instanceAdminKeys.dimension(resource,id,options?.mode,options?.include_child_issues),queryFn:()=>api.getInstanceAdminDimension(resource,id,options)});
