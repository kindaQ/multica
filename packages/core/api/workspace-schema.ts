import { z } from "zod";

export const WorkspaceSchema = z.object({
  id: z.string(), name: z.string(), slug: z.string(),
  description: z.string().nullable().default(null), context: z.string().nullable().default(null),
  settings: z.object({
    project_memory_enabled: z.boolean().default(false),
    memory_manager_runtime_id: z.string().optional(),
  }).catchall(z.unknown()).default({ project_memory_enabled: false }),
  repos: z.array(z.object({ url: z.string(), description: z.string().optional() })).default([]),
  issue_prefix: z.string(), avatar_url: z.string().nullable().default(null),
  created_at: z.string(), updated_at: z.string(),
});
