import { z } from "zod";
import type {
  WorkflowDefinition,
  WorkflowRelease,
  WorkflowReleaseSummary,
} from "./types";

/**
 * Schemas for the workflow release endpoints.
 *
 * They stay lenient on purpose: enums are plain strings so a newer backend
 * that adds an outcome or stage kind still parses, and every optional field
 * has a default so a partial payload renders instead of throwing.
 */

const stringMapSchema = z
  .record(z.string(), z.string())
  .catch({});

const stringListSchema = z.array(z.string()).catch([]);

export const WorkflowTransitionSchema = z
  .object({
    outcome: z.string().catch(""),
    when: stringMapSchema.optional(),
    next: z.string().catch(""),
  })
  .catch({ outcome: "", next: "" });

export const WorkflowActionSchema = z
  .object({
    name: z.string().catch(""),
    script: z.string().catch(""),
    capability: z.string().catch(""),
    external: z.boolean().catch(false),
  })
  .catch({ name: "", script: "", capability: "", external: false });

export const WorkflowStageSchema = z
  .object({
    kind: z.string().nullish().catch(undefined),
    title: z.string().catch(""),
    role: z.string().catch(""),
    skills: stringListSchema,
    required_artifacts: stringListSchema.optional(),
    published_artifacts: stringListSchema.optional(),
    approval_outcomes: stringListSchema.optional(),
    approval_when: stringMapSchema.optional(),
    decline_next: z.string().nullish().catch(undefined),
    notify: z.boolean().nullish().catch(undefined),
    notify_start: z.boolean().nullish().catch(undefined),
    issue_scope: z.string().nullish().catch(undefined),
    updates: stringListSchema.optional(),
    max_visits: z.number().int().nullish().catch(undefined),
    rework_approval_after: z.number().int().nullish().catch(undefined),
    transitions: z.array(WorkflowTransitionSchema).catch([]),
    actions: z.array(WorkflowActionSchema).nullish().catch(undefined),
  })
  .catch({ title: "", role: "", skills: [], transitions: [] });

export const WorkflowDefinitionSchema = z
  .object({
    api_version: z.string().catch(""),
    name: z.string().catch(""),
    version: z.string().catch(""),
    entry: z.string().catch(""),
    roles: stringListSchema,
    stages: z.record(z.string(), WorkflowStageSchema).catch({}),
    variables: z.record(z.string(), stringListSchema).nullish().catch(undefined),
    defaults: stringMapSchema.optional(),
    auxiliary_roles: stringMapSchema.optional(),
    role_instructions: stringMapSchema.optional(),
    context_file: z.string().nullish().catch(undefined),
    prepare: z.string().nullish().catch(undefined),
    issue_scope: z.string().nullish().catch(undefined),
  })
  .catch({
    api_version: "",
    name: "",
    version: "",
    entry: "",
    roles: [],
    stages: {},
  });

export const WorkflowReleaseSchema = z
  .object({
    id: z.string().catch(""),
    name: z.string().catch(""),
    version: z.string().catch(""),
    content_hash: z.string().catch(""),
    created_at: z.string().catch(""),
    enabled: z.boolean().catch(false),
    definition: WorkflowDefinitionSchema,
    files: stringListSchema,
  })
  .catch({
    id: "",
    name: "",
    version: "",
    content_hash: "",
    created_at: "",
    enabled: false,
    definition: {
      api_version: "",
      name: "",
      version: "",
      entry: "",
      roles: [],
      stages: {},
    },
    files: [],
  });

export const WorkflowReleaseSummarySchema = z
  .object({
    id: z.string().catch(""),
    workspace_id: z.string().catch(""),
    enabled: z.boolean().catch(false),
    name: z.string().catch(""),
    version: z.string().catch(""),
    content_hash: z.string().catch(""),
    created_by: z.string().catch(""),
    created_at: z.string().catch(""),
  })
  .catch({
    id: "",
    workspace_id: "",
    enabled: false,
    name: "",
    version: "",
    content_hash: "",
    created_by: "",
    created_at: "",
  });

export const WorkflowReleaseListSchema = z
  .array(WorkflowReleaseSummarySchema)
  .catch([]);

export const EMPTY_WORKFLOW_RELEASE_LIST: WorkflowReleaseSummary[] = [];

export const EMPTY_WORKFLOW_RELEASE: WorkflowRelease = {
  id: "",
  name: "",
  version: "",
  content_hash: "",
  created_at: "",
  enabled: false,
  definition: {
    api_version: "",
    name: "",
    version: "",
    entry: "",
    roles: [],
    stages: {},
  },
  files: [],
};

export const EMPTY_WORKFLOW_DEFINITION: WorkflowDefinition = {
  api_version: "",
  name: "",
  version: "",
  entry: "",
  roles: [],
  stages: {},
};

export const EMPTY_WORKFLOW_STAGE_RESOURCES = {
  role: "", context_file: "", role_file: "", agents: [], skills: [],
};
export const WorkflowStageResourcesSchema = z.object({
  role: z.string().catch(""),
  context_file: z.string().catch(""),
  role_file: z.string().catch(""),
  agents: z.array(z.object({
    id: z.string().catch(""), name: z.string().catch(""),
    squad_id: z.string().catch(""), squad_name: z.string().catch(""),
  })).catch([]),
  skills: z.array(z.object({
    name: z.string().catch(""), path: z.string().catch(""), files: stringListSchema,
    workspace_skill_id: z.string().catch(""),
  })).catch([]),
}).catch(EMPTY_WORKFLOW_STAGE_RESOURCES);

export const EMPTY_WORKFLOW_RELEASE_FILE = { path: "", content: "" };
export const WorkflowReleaseFileSchema = z.object({
  path: z.string().catch(""), content: z.string().catch(""),
}).catch(EMPTY_WORKFLOW_RELEASE_FILE);
