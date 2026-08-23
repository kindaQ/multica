export interface InstanceOverviewCounts {
  user_count: number;
  workspace_count: number;
  issue_count: number;
  agent_count: number;
  runtime_count: number;
  task_count: number;
  active_task_count: number;
  completed_task_count: number;
  failed_task_count: number;
  token_count: number;
}

export interface InstanceTaskTrendPoint {
  day: string;
  task_count: number;
  completed_count: number;
  failed_count: number;
  token_count: number;
}

export interface InstanceOverview {
  counts: InstanceOverviewCounts;
  trend: InstanceTaskTrendPoint[];
  issue_trend: InstanceIssueTrendPoint[];
}

export interface InstanceIssueTrendPoint { day: string; created_count: number; completed_count: number; }

export interface InstanceUser {
  id: string;
  name: string;
  email: string;
  avatar_url: string | null;
  created_at: string;
  updated_at: string;
  workspace_count: number;
  agent_count: number;
  task_count: number;
  initiated_task_count: number;
  token_count: number;
  initiated_token_count: number;
  is_instance_admin: boolean;
}

export interface InstanceWorkspace {
  id: string;
  name: string;
  slug: string;
  issue_prefix: string;
  created_at: string;
  updated_at: string;
  member_count: number;
  agent_count: number;
  issue_count: number;
  runtime_count: number;
  task_count: number;
  token_count: number;
}

export interface InstanceIssue {
  id: string;
  parent_issue_id: string | null;
  depth: number;
  number: number;
  key: string;
  title: string;
  status: string;
  priority: string;
  created_at: string;
  updated_at: string;
  workspace_id: string;
  workspace_name: string;
  workspace_slug: string;
  agent_id: string | null;
  agent_name: string;
  completed_at: string | null;
  direct_task_count: number;
  direct_token_count: number;
  subtree_task_count: number;
  subtree_token_count: number;
}

export interface InstanceAgent {
  id: string;
  name: string;
  status: string;
  runtime_mode: string;
  created_at: string;
  updated_at: string;
  workspace_id: string;
  workspace_name: string;
  workspace_slug: string;
  owner_id: string | null;
  owner_name: string;
  runtime_id: string;
  runtime_name: string;
  task_count: number;
  completed_task_count: number;
  token_count: number;
  activity_30d: number[];
}

export interface InstanceRuntime {
  id: string;
  name: string;
  provider: string;
  runtime_mode: string;
  status: string;
  last_seen_at: string | null;
  created_at: string;
  updated_at: string;
  workspace_id: string;
  workspace_name: string;
  workspace_slug: string;
  owner_id: string | null;
  owner_name: string;
  agent_count: number;
  task_count: number;
  token_count: number;
}

export interface InstanceAdminTask {
  id: string; status: string; issue_id: string; issue_key: string; issue_title: string;
  workspace_id: string; workspace_name: string; workspace_slug: string;
  agent_id: string; agent_name: string; runtime_id: string; runtime_name: string;
  owner_user_id: string | null; owner_name: string | null; initiator_user_id: string | null; initiator_name: string | null;
  providers: string; models: string; created_at: string; started_at: string | null; completed_at: string | null;
  duration_ms: number; input_tokens: number; output_tokens: number; cache_read_tokens: number; cache_write_tokens: number;
  token_count: number; error: string | null;
}

export interface InstanceAdminTaskFilters {
  date?: string; date_from?: string; date_to?: string; workspace_id?: string; owner_user_id?: string;
  initiator_user_id?: string; issue_id?: string; include_child_issues?: boolean; agent_id?: string;
  runtime_id?: string; provider?: string; model?: string; status?: string; limit?: number; offset?: number;
}

export interface InstanceAdminTaskList { tasks: InstanceAdminTask[]; total: number; }
export interface InstanceAdminUsageSummary {
  task_count: number; completed_task_count: number; failed_task_count: number; input_tokens: number; output_tokens: number;
  cache_read_tokens: number; cache_write_tokens: number; token_count: number;
}
export interface InstanceAdminDimensionEntity { id: string; dimension: "user" | "workspace" | "issue" | "agent" | "runtime"; name: string; subtitle: string; }
export interface InstanceAdminDimensionDetail { entity: InstanceAdminDimensionEntity; summary: InstanceAdminUsageSummary; trend: InstanceTaskTrendPoint[]; }

export interface InstanceAdmin {
  email: string;
  user_id: string | null;
  user_name: string;
  avatar_url: string | null;
  status: "pending" | "active";
  created_at: string;
  activated_at: string | null;
}
