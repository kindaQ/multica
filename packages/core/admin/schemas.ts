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
    running_task_count: count,
    running_agent_count: count,
    running_issue_count: count,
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
  issue_trend: z.array(z.object({ day: z.string().default(""), created_count: count, completed_count: count })).default([]),
  tool_analytics: z.object({
    summary: z.object({
      call_count: count,
      result_count: count,
      task_count: count,
      failed_task_count: count,
      failed_task_rate: count,
      unique_tool_count: count,
    }),
    top_tools: z.array(z.object({ tool: z.string().default(""), call_count: count, task_count: count, failed_task_count: count })).default([]),
    trend: z.array(z.object({ day: z.string().default(""), call_count: count, failed_task_call_count: count })).default([]),
  }).default({
    summary: { call_count: 0, result_count: 0, task_count: 0, failed_task_count: 0, failed_task_rate: 0, unique_tool_count: 0 },
    top_tools: [],
    trend: [],
  }),
  recent_tasks: z.array(z.object({
    id: z.string(), issue_id: z.string(), issue_number: count, issue_key: z.string().default(""), issue_title: z.string().default(""), issue_status: z.string().default(""),
    workspace_id: z.string(), workspace_name: z.string().default(""), workspace_slug: z.string().default(""), status: z.string().default(""),
    created_at: z.string().default(""), started_at: z.string().nullable().default(null), completed_at: z.string().nullable().default(null), duration_ms: count,
    agent_id: z.string(), agent_name: z.string().default(""), runtime_id: z.string(), runtime_name: z.string().default(""), token_count: count, tool_call_count: count,
    error: z.string().default(""), failure_reason: z.string().default(""),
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
  workspace_count: count, agent_count: count, task_count: count, token_count: count, is_instance_admin: z.boolean().default(false),
})).default([]) });

export const InstanceWorkspacesSchema = z.object({ workspaces: z.array(z.object({
  ...common, name: z.string().default(""), slug: z.string().default(""), issue_prefix: z.string().default(""),
  member_count: count, agent_count: count, issue_count: count, runtime_count: count, task_count: count, token_count: count,
})).default([]) });

export const InstanceIssuesSchema = z.object({ issues: z.array(z.object({
  ...common, parent_issue_id: z.string().nullable().default(null), depth: count, number: count, key: z.string().default(""), title: z.string().default(""), status: z.string().default(""), priority: z.string().default(""), completed_at: z.string().nullable().default(null),
  workspace_id: z.string(), workspace_name: z.string().default(""), workspace_slug: z.string().default(""),
  agent_id: z.string().nullable().default(null), agent_name: z.string().default(""), direct_task_count: count, direct_token_count: count, subtree_task_count: count, subtree_token_count: count,
})).default([]) });

export const InstanceAgentsSchema = z.object({ agents: z.array(z.object({
  ...common, name: z.string().default(""), status: z.string().default(""), runtime_mode: z.string().default(""),
  workspace_id: z.string(), workspace_name: z.string().default(""), workspace_slug: z.string().default(""),
  owner_id: z.string().nullable().default(null), owner_name: z.string().default(""), runtime_id: z.string(), runtime_name: z.string().default(""),
  task_count: count, completed_task_count: count, token_count: count, activity_30d: z.array(count).default([]),
})).default([]) });

export const InstanceRuntimesSchema = z.object({ runtimes: z.array(z.object({
  ...common, name: z.string().default(""), provider: z.string().default(""), runtime_mode: z.string().default(""), status: z.string().default(""),
  last_seen_at: z.string().nullable().default(null), workspace_id: z.string(), workspace_name: z.string().default(""), workspace_slug: z.string().default(""),
  owner_id: z.string().nullable().default(null), owner_name: z.string().default(""), agent_count: count, task_count: count, token_count: count,
})).default([]) });

export const InstanceIssueTaskSchema = z.object({
  id: z.string(), issue_id: z.string(), status: z.string().default(""), created_at: z.string().default(""), started_at: z.string().nullable().default(null), completed_at: z.string().nullable().default(null), duration_ms: count,
  agent_id: z.string(), agent_name: z.string().default(""), runtime_id: z.string(), runtime_name: z.string().default(""), owner_name: z.string().default(""),
  input_tokens: count, output_tokens: count, cache_read_tokens: count, cache_write_tokens: count, token_count: count,
  providers: z.string().default(""), models: z.string().default(""), tool_call_count: count, tool_result_count: count, error: z.string().default(""), failure_reason: z.string().default(""),
});

export const InstanceIssueTasksSchema = z.object({ tasks: z.array(InstanceIssueTaskSchema).default([]) });

export const InstanceIssueTaskDetailSchema = z.object({
  task: InstanceIssueTaskSchema,
  usage: z.array(z.object({ provider: z.string().default(""), model: z.string().default(""), input_tokens: count, output_tokens: count, cache_read_tokens: count, cache_write_tokens: count, cost_usd_ticks: count })).default([]),
  tool_metrics: z.array(z.object({ tool: z.string().default(""), call_count: count, result_count: count })).default([]),
  tool_messages: z.array(z.object({ seq: count, type: z.enum(["tool_use", "tool_result"]), tool: z.string().default(""), input: z.unknown().nullable().default(null), output: z.string().default(""), created_at: z.string().default("") })).default([]),
});

export const InstanceAdminDimensionSchema=z.object({entity:z.object({id:z.string(),dimension:z.enum(["user","workspace","issue","agent","runtime"]),name:z.string().default(""),subtitle:z.string().default("")}),summary:z.object({task_count:count,completed_task_count:count,failed_task_count:count,input_tokens:count,output_tokens:count,cache_read_tokens:count,cache_write_tokens:count,token_count:count}),trend:z.array(z.object({day:z.string().default(""),task_count:count,completed_count:count,failed_count:count,token_count:count})).default([])});

export const InstanceAdminSchema = z.object({
  email: z.string(), user_id: z.string().nullable().default(null), user_name: z.string().default(""), avatar_url: z.string().nullable().default(null),
  status: z.enum(["pending", "active"]), created_at: z.string().default(""), activated_at: z.string().nullable().default(null),
});

export const InstanceAdminsSchema = z.object({ admins: z.array(InstanceAdminSchema).default([]) });

export const InstanceAdminMutationSchema = z.object({ admin: InstanceAdminSchema });
