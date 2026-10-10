"use client";

import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { workspaceListOptions } from "@multica/core/workspace";

/**
 * Which instance-admin workspaces the signed-in account may actually operate in.
 *
 * The admin API is GET-only for issues — there is no admin-side write endpoint at
 * all — so "cannot operate" is enforced by the server, not by hiding a button.
 * What this hook decides is where a card LINKS to, and how the card presents
 * itself:
 *
 *   - a workspace the account is a member of → the product issue page, where the
 *     full editing surface lives;
 *   - any other workspace → the admin read-only detail page.
 *
 * Membership comes from `listWorkspaces()`, which is already scoped to the
 * signed-in account by the server. Reusing it keeps the backend the single
 * source of truth for "may I operate here" instead of inventing a second rule.
 */
export interface AdminWorkspaceAccess {
  /** Membership is still loading; treat every workspace as read-only meanwhile. */
  isPending: boolean;
  /** slug → workspace id, for workspaces the account belongs to. */
  writableBySlug: ReadonlyMap<string, string>;
  /** workspace id → workspace id, for the same set. */
  writableIds: ReadonlySet<string>;
  /** Whether the account may operate inside this workspace. */
  canWrite: (workspaceId: string) => boolean;
}

export function useAdminWorkspaceAccess(): AdminWorkspaceAccess {
  const { data, isPending } = useQuery(workspaceListOptions());

  // Both collections are rebuilt only when the membership list itself changes.
  // Consumers pass them into useMemo dependency lists, so a fresh Map/Set on
  // every render would re-derive the whole view model per render.
  const writableBySlug = useMemo(() => {
    const map = new Map<string, string>();
    for (const workspace of data ?? []) map.set(workspace.slug, workspace.id);
    return map;
  }, [data]);

  const writableIds = useMemo(() => new Set(writableBySlug.values()), [writableBySlug]);

  return useMemo<AdminWorkspaceAccess>(() => ({
    isPending,
    writableBySlug,
    writableIds,
    canWrite: (workspaceId: string) => writableIds.has(workspaceId),
  }), [isPending, writableBySlug, writableIds]);
}