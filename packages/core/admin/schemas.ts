import { z } from "zod";

const count = z.number().default(0);

export const InstanceOverviewSchema = z.object({
  counts: z.object({
    user_count: count,
    workspace_count: count,
    issue_count: count,
    agent_count: count,
    runtime_count: count,
    task_count: count,
    active_task_count: count,
    completed_task_count: count,
    failed_task_count: count,
    token_count: count,
  }),
  trend: z.array(z.object({
    day: z.string().default(""),
    task_count: count,
    completed_count: count,
    failed_count: count,
    token_count: count,
  })).default([]),
});

const common = {
  id: z.string(),
  created_at: z.string().default(""),
  updated_at: z.string().default(""),
};

export const InstanceUsersSchema = z.object({ users: z.array(z.object({
  ...common,
  name: z.string().default(""), email: z.string().default(""), avatar_url: z.string().nullable().default(null),
  workspace_count: count, agent_count: count, task_count: count, is_instance_admin: z.boolean().default(false),
})).default([]) });

export const InstanceWorkspacesSchema = z.object({ workspaces: z.array(z.object({
  ...common, name: z.string().default(""), slug: z.string().default(""), issue_prefix: z.string().default(""),
  member_count: count, agent_count: count, issue_count: count, runtime_count: count, task_count: count,
})).default([]) });

export const InstanceIssuesSchema = z.object({ issues: z.array(z.object({
  ...common, number: count, title: z.string().default(""), status: z.string().default(""), priority: z.string().default(""),
  workspace_id: z.string(), workspace_name: z.string().default(""), workspace_slug: z.string().default(""),
  agent_id: z.string().nullable().default(null), agent_name: z.string().default(""), task_count: count,
})).default([]) });

export const InstanceAgentsSchema = z.object({ agents: z.array(z.object({
  ...common, name: z.string().default(""), status: z.string().default(""), runtime_mode: z.string().default(""),
  workspace_id: z.string(), workspace_name: z.string().default(""), workspace_slug: z.string().default(""),
  owner_id: z.string().nullable().default(null), owner_name: z.string().default(""), runtime_id: z.string(), runtime_name: z.string().default(""),
  task_count: count, completed_task_count: count, activity_30d: z.array(count).default([]),
})).default([]) });

export const InstanceRuntimesSchema = z.object({ runtimes: z.array(z.object({
  ...common, name: z.string().default(""), provider: z.string().default(""), runtime_mode: z.string().default(""), status: z.string().default(""),
  last_seen_at: z.string().nullable().default(null), workspace_id: z.string(), workspace_name: z.string().default(""), workspace_slug: z.string().default(""),
  owner_id: z.string().nullable().default(null), owner_name: z.string().default(""), agent_count: count, task_count: count,
})).default([]) });

export const InstanceAdminSchema = z.object({
  email: z.string(), user_id: z.string().nullable().default(null), user_name: z.string().default(""), avatar_url: z.string().nullable().default(null),
  status: z.enum(["pending", "active"]), created_at: z.string().default(""), activated_at: z.string().nullable().default(null),
});

export const InstanceAdminsSchema = z.object({ admins: z.array(InstanceAdminSchema).default([]) });

export const InstanceAdminMutationSchema = z.object({ admin: InstanceAdminSchema });
