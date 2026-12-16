export interface InstanceOverviewCounts {
  user_count: number;
  workspace_count: number;
  issue_count: number;
  completed_issue_count: number;
  blocked_issue_count: number;
  agent_count: number;
  runtime_count: number;
  task_count: number;
  active_task_count: number;
  running_task_count: number;
  running_agent_count: number;
  running_issue_count: number;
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
  tool_analytics: InstanceToolAnalytics;
}

export interface InstanceIssueTrendPoint { day: string; created_count: number; completed_count: number; }

export interface InstanceToolSummary {
  call_count: number;
  result_count: number;
  task_count: number;
  failed_task_count: number;
  failed_task_rate: number;
  unique_tool_count: number;
}

export interface InstanceTopTool {
  tool: string;
  call_count: number;
  task_count: number;
  failed_task_count: number;
}

export interface InstanceToolTrendPoint {
  day: string;
  call_count: number;
  failed_task_call_count: number;
}

export interface InstanceToolAnalytics {
  summary: InstanceToolSummary;
  top_tools: InstanceTopTool[];
  trend: InstanceToolTrendPoint[];
}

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
  token_count: number;
  is_instance_admin: boolean;
}

export interface InstanceWorkspace {
  id: string;
  name: string;
  slug: string;
  issue_prefix: string;
  /** When TRUE the admin issue surface seeds its workspace filter with this row
   * on first load. Read through `default_visible` from `GET /api/admin/workspaces`
   * and written via `PATCH /api/admin/workspaces/{id}/default-visible` (instance
   * admin or workspace owner). Off by default; empty list means "show all". */
  default_visible: boolean;
  created_at: string;
  updated_at: string;
  owner_id: string | null;
  owner_name: string;
  owner_email: string;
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

export interface InstanceIssueFilters {
  search?: string;
  /** One or many workspace IDs. The client joins them with "," before the
   * request; the server `string_to_array($2, ',')::uuid[]` filter already
   * accepts this form, so an empty array means "no workspace filter". */
  workspace_id?: string[];
  owner_user_id?: string;
  agent_id?: string;
  runtime_id?: string;
  status?: string;
  status_category?: string;
  task_status?: string;
  task_date?: string;
  date_from?: string;
  date_to?: string;
}

export interface InstanceIssueTask {
  id: string;
  issue_id: string;
  status: string;
  created_at: string;
  started_at: string | null;
  completed_at: string | null;
  duration_ms: number;
  agent_id: string;
  agent_name: string;
  runtime_id: string;
  runtime_name: string;
  owner_name: string;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  token_count: number;
  providers: string;
  models: string;
  tool_call_count: number;
  tool_result_count: number;
  error: string;
  failure_reason: string;
}

export interface InstanceTaskUsage {
  provider: string;
  model: string;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost_usd_ticks: number;
}

export interface InstanceTaskToolMetric { tool: string; call_count: number; result_count: number; }

export interface InstanceTaskToolMessage {
  seq: number;
  type: "tool_use" | "tool_result";
  tool: string;
  input: unknown;
  output: string;
  created_at: string;
}

export interface InstanceIssueTaskDetail {
  task: InstanceIssueTask;
  usage: InstanceTaskUsage[];
  tool_metrics: InstanceTaskToolMetric[];
  tool_messages: InstanceTaskToolMessage[];
}
export interface InstanceAdminUsageSummary {
  task_count: number; completed_task_count: number; failed_task_count: number; input_tokens: number; output_tokens: number;
  cache_read_tokens: number; cache_write_tokens: number; token_count: number;
}
export interface InstanceAdminDimensionEntity { id: string; dimension: "user" | "workspace" | "issue" | "agent" | "runtime"; name: string; subtitle: string; workspace_id?: string | null; workspace_slug?: string | null; }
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
