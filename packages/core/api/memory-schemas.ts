import { z } from "zod";
import { AgentTaskSchema } from "./schemas";

export const ProjectMemoryCountSchema = z.object({
  count: z.number().int().nonnegative(),
});

export const ProjectMemorySchema = z.object({
  scope: z.enum(["project", "workspace"]).catch("project").optional(),
  id: z.string(), key: z.string(), title: z.string(),
  summary: z.string().default(""), content: z.string(),
  applicability: z.string().default(""), keywords: z.string().default(""),
  state: z.enum(["active", "candidate", "deleted"]).catch("candidate"),
  revision: z.number().int().positive(), curated: z.boolean().default(false),
  sources: z.array(z.object({ task_id: z.string().optional(), message_id: z.string().optional(), issue_id: z.string().optional(), chat_session_id: z.string().optional(), note: z.string().optional() })).default([]),
  updated_at: z.string().default(""),
});
export type ProjectMemory = z.infer<typeof ProjectMemorySchema>;
export type ProjectMemoryWrite = Omit<ProjectMemory, "id" | "revision" | "curated" | "updated_at" | "scope" | "sources"> & { expected_revision: number };
export const MemoryJobSchema = z.object({
  id: z.string(), state: z.enum(["waiting_idle", "pending", "running", "submitted", "completed", "failed", "cancelled"]).catch("pending"),
  available_at: z.string().catch(""), source_title: z.string().catch(""),
  error: z.string().default(""), created_at: z.string().default(""), task_id: z.string().nullable().default(null),
  source_kind: z.enum(["issue", "chat", "manual", "autopilot", "unknown"]).catch("unknown").optional(),
  executed_at: z.string().catch("").optional(),
  result_text: z.string().catch("").optional(),
  result_available: z.boolean().catch(false).optional(),
  changes: z.array(z.object({
    memory_id: z.string(), title: z.string(), action: z.enum(["created", "updated", "deleted"]),
    before_title: z.string().nullish(), before_content: z.string().nullish(), after_content: z.string().nullish(),
  })).catch([]).optional(),
  run: AgentTaskSchema.pick({ id: true, agent_id: true, runtime_id: true, issue_id: true, priority: true, dispatched_at: true, started_at: true, completed_at: true, result: true, error: true, created_at: true }).extend({ status: z.enum(["queued", "dispatched", "waiting_local_directory", "deferred", "running", "completed", "failed", "cancelled"]).catch("cancelled") }).nullish().catch(null),
});
export type MemoryJob = z.infer<typeof MemoryJobSchema>;
export const ProjectMemoriesSchema = z.object({
  entries: z.array(ProjectMemorySchema).default([]), revision: z.number().default(0),
  jobs: z.array(MemoryJobSchema).nullish().transform((v) => v ?? []),
  manager_id: z.string().nullable().default(null), has_more: z.boolean().default(false),
});
export const EMPTY_PROJECT_MEMORIES: z.infer<typeof ProjectMemoriesSchema> = { entries: [], revision: 0, jobs: [], manager_id: null, has_more: false };
