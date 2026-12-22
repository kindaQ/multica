"use client";

import { createContext, use, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import type { Workspace } from "../types";
import { workspaceListOptions } from "../workspace/queries";
import { paths, type WorkspacePaths } from "./paths";

/**
 * Context for the current workspace slug (read from URL by the platform layer).
 *
 * apps/web populates this from Next.js `params.workspaceSlug` in
 * [workspaceSlug]/layout.tsx. apps/desktop populates it from react-router's
 * `useParams()` in the workspace route layout.
 *
 * packages/core/ cannot import next/navigation or react-router-dom directly,
 * so the slug arrives via this Context — mirroring how WorkspaceIdProvider
 * already works for workspace IDs.
 */
const WorkspaceSlugContext = createContext<string | null>(null);

/**
 * Per-tree override for slug + workspace. Pages that render the product
 * workspace-scoped components from outside a `/[workspaceSlug]/...` route
 * (currently only the instance-admin issue detail page) populate this so
 * the `useWorkspaceSlug` / `useCurrentWorkspace` hooks can answer the
 * product components without an extra URL segment.
 */
interface WorkspaceOverride {
  slug: string;
  workspace: Workspace;
}

const WorkspaceOverrideContext = createContext<WorkspaceOverride | null>(null);

export function WorkspaceOverrideProvider({
  slug,
  workspace,
  children,
}: {
  slug: string;
  workspace: Workspace;
  children: ReactNode;
}) {
  return (
    <WorkspaceOverrideContext.Provider value={{ slug, workspace }}>
      {children}
    </WorkspaceOverrideContext.Provider>
  );
}

export function WorkspaceSlugProvider({
  slug,
  children,
}: {
  slug: string | null;
  children: ReactNode;
}) {
  return (
    <WorkspaceSlugContext.Provider value={slug}>
      {children}
    </WorkspaceSlugContext.Provider>
  );
}

/** Current workspace slug from URL, or null outside workspace-scoped routes. */
export function useWorkspaceSlug(): string | null {
  const override = use(WorkspaceOverrideContext);
  const slug = use(WorkspaceSlugContext);
  if (override) return override.slug;
  return slug;
}

/** Same as useWorkspaceSlug, but throws if called outside a workspace route. */
export function useRequiredWorkspaceSlug(): string {
  const slug = useWorkspaceSlug();
  if (!slug) {
    throw new Error(
      "useRequiredWorkspaceSlug called outside a workspace-scoped route",
    );
  }
  return slug;
}

/**
 * The currently-selected workspace, derived from URL slug + React Query list.
 * Returns null if slug is missing or doesn't match any workspace in the list.
 */
export function useCurrentWorkspace(): Workspace | null {
  const override = use(WorkspaceOverrideContext);
  const slug = useWorkspaceSlug();
  const { data: list = [] } = useQuery(workspaceListOptions());
  if (override) return override.workspace;
  if (!slug) return null;
  return list.find((w) => w.slug === slug) ?? null;
}

/**
 * Optional override for `useWorkspacePaths()`. Renders outside the normal
 * workspace route tree (e.g. instance-admin pages) can supply a precomputed
 * `WorkspacePaths` so the product components still resolve their in-app
 * links without forcing the page into a `/[workspaceSlug]/...` route.
 *
 * Use `paths.workspace(slug)` to build the value when you have a known slug.
 */
const WorkspacePathsContext = createContext<WorkspacePaths | null>(null);

export function WorkspacePathsProvider({
  paths: value,
  children,
}: {
  paths: WorkspacePaths;
  children: ReactNode;
}) {
  return (
    <WorkspacePathsContext.Provider value={value}>
      {children}
    </WorkspacePathsContext.Provider>
  );
}

/**
 * Evaluates a workspace-scoped release/dogfood flag returned by the server on
 * the active workspace record (`Workspace.feature_flags`). Fails closed to
 * `defaultValue` while loading, for guests, or against older servers.
 */
export function useWorkspaceFeatureEnabled(key: string, defaultValue = false): boolean {
  const workspace = useCurrentWorkspace();
  const value = workspace?.feature_flags?.[key];
  return typeof value === "boolean" ? value : defaultValue;
}

/**
 * Path builder bound to the current workspace. Throws if called outside a
 * workspace route and no override is in scope — for cross-workspace links
 * use `paths.workspace(slug)` directly.
 */
export function useWorkspacePaths(): WorkspacePaths {
  const override = use(WorkspacePathsContext);
  const slug = useWorkspaceSlug();
  if (override) return override;
  if (!slug) {
    throw new Error(
      "useWorkspacePaths called outside a workspace-scoped route",
    );
  }
  return paths.workspace(slug);
}
