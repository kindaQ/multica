"use client";

import { useCallback } from "react";
import { useQuery } from "@tanstack/react-query";
import { useRouter, useSearchParams } from "next/navigation";
import { instanceWorkspacesOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";

/**
 * Single-select workspace filter rendered as the second cell of the admin
 * issue filter form, alongside the search box, owner, date range and submit
 * button.
 *
 * The URL is the single source of truth: the first option ("全部") clears
 * `workspace_id`, every other option writes its workspace id verbatim.
 * Pushing the URL triggers a refetch of the issue list; the admin overview's
 * drill-down links already land here with `workspace_id` set.
 */
export function AdminWorkspaceFilter() {
  const router = useRouter();
  const params = useSearchParams();
  const query = useQuery(instanceWorkspacesOptions("", 0, 200));

  const current = params.get("workspace_id") ?? "";

  const writeUrl = useCallback(
    (next: string) => {
      const url = new URLSearchParams(params);
      if (next) url.set("workspace_id", next);
      else url.delete("workspace_id");
      router.push(`${paths.admin.issues()}${url.size ? `?${url}` : ""}`);
    },
    [params, router],
  );

  return (
    <select
      aria-label="Workspace"
      value={current}
      onChange={(event) => writeUrl(event.target.value)}
      disabled={query.isLoading}
      className="h-9 rounded-md border border-input bg-background px-3 text-body disabled:opacity-60"
    >
      <option value="">全部 Workspace</option>
      {(query.data ?? []).map((workspace) => (
        <option key={workspace.id} value={workspace.id}>
          {workspace.name}
        </option>
      ))}
    </select>
  );
}
