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
}

export interface InstanceIssue {
  id: string;
  number: number;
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
  task_count: number;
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
}

export interface InstanceAdmin {
  email: string;
  user_id: string | null;
  user_name: string;
  avatar_url: string | null;
  status: "pending" | "active";
  created_at: string;
  activated_at: string | null;
}
