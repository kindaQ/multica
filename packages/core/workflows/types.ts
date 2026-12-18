/**
 * Workflow release shapes mirrored from the server's YAML workflow engine.
 *
 * The server owns the definition contract (`server/internal/workflow`), so
 * these types describe what the API returns — they are not a second source of
 * truth. Unknown enum values must survive parsing: an older desktop client
 * can meet a newer backend that adds an outcome or stage kind.
 */

export const WORKFLOW_OUTCOMES = [
  "completed",
  "needs_review",
  "incomplete",
  "rework",
  "blocked",
  "failed",
] as const;

export type WorkflowOutcome = (typeof WORKFLOW_OUTCOMES)[number];

export const WORKFLOW_STAGE_KINDS = ["agent", "action"] as const;

export type WorkflowStageKind = (typeof WORKFLOW_STAGE_KINDS)[number];

export interface WorkflowTransition {
  outcome: string;
  when?: Record<string, string>;
  next: string;
}

export interface WorkflowAction {
  name: string;
  script: string;
  capability: string;
  external?: boolean;
}

export interface WorkflowStage {
  kind?: string;
  title: string;
  role: string;
  skills: string[];
  required_artifacts?: string[];
  published_artifacts?: string[];
  approval_outcomes?: string[];
  approval_when?: Record<string, string>;
  decline_next?: string;
  notify?: boolean;
  notify_start?: boolean;
  issue_scope?: string;
  updates?: string[];
  max_visits?: number;
  rework_approval_after?: number;
  transitions: WorkflowTransition[];
  actions?: WorkflowAction[];
}

export interface WorkflowDefinition {
  api_version: string;
  name: string;
  version: string;
  entry: string;
  roles: string[];
  stages: Record<string, WorkflowStage>;
  variables?: Record<string, string[]>;
  defaults?: Record<string, string>;
  auxiliary_roles?: Record<string, string>;
  role_instructions?: Record<string, string>;
  context_file?: string;
  prepare?: string;
  issue_scope?: string;
}

/** A published release as stored by the server, without its bundle files. */
export interface WorkflowRelease {
  id: string;
  name: string;
  version: string;
  content_hash: string;
  created_at: string;
  enabled: boolean;
  definition: WorkflowDefinition;
  files: string[];
}

/** The lightweight row returned by the release list endpoint. */
export interface WorkflowReleaseSummary {
  enabled: boolean;
  id: string;
  workspace_id: string;
  name: string;
  version: string;
  content_hash: string;
  created_by: string;
  created_at: string;
}

export interface WorkflowStageResources {
  role: string;
  context_file: string;
  role_file: string;
  agents: { id: string; name: string; squad_id: string; squad_name: string }[];
  skills: { name: string; path: string; files: string[]; workspace_skill_id: string }[];
}

export interface WorkflowReleaseFile {
  path: string;
  content: string;
}
