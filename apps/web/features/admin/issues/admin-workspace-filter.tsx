"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useRouter, useSearchParams } from "next/navigation";
import { instanceWorkspacesOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Checkbox } from "@multica/ui/components/ui/checkbox";
import { Popover, PopoverContent, PopoverTrigger } from "@multica/ui/components/ui/popover";
import { cn } from "@multica/ui/lib/utils";

/**
 * Multi-select workspace filter for the instance-admin issue surface.
 *
 * The URL stays the single source of truth. `?workspace_id=id1,id2,id3` is
 * parsed into the selected set and re-joined on every change; the server
 * already accepts the comma-separated form (`string_to_array($2, ',')::uuid[]`
 * in ListInstanceAdminIssues).
 *
 * When the URL has no `workspace_id`, this component seeds the selection
 * exactly once with the workspaces flagged `default_visible=true` in the admin
 * workspace list. After the first write the URL is the source of truth, so a
 * user clearing the filter (or pointing at one workspace) sticks across
 * navigations and refreshes. An empty list of `default_visible` rows means
 * "show all" — same behaviour as before this column existed.
 */
export function AdminWorkspaceFilter() {
  const router = useRouter();
  const params = useSearchParams();
  const query = useQuery(instanceWorkspacesOptions("", 0, 200));
  const [open, setOpen] = useState(false);

  const urlIds = useMemo(() => parseWorkspaceIds(params.get("workspace_id")), [params]);

  // Seed once on first load when the URL is silent. After this writes the
  // default selection into the URL, the URL takes over and this ref keeps it
  // from re-seeding on every render.
  const seeded = useRef(urlIds !== null);
  useEffect(() => {
    if (seeded.current) return;
    if (query.isLoading || !query.data) return;
    seeded.current = true;
    const defaults = query.data.filter((workspace) => workspace.default_visible).map((workspace) => workspace.id);
    writeUrl(params, router, defaults);
  }, [query.isLoading, query.data, params, router]);

  const selectedIds = urlIds ?? [];

  const toggle = (id: string) => {
    const next = selectedIds.includes(id) ? selectedIds.filter((item) => item !== id) : [...selectedIds, id];
    writeUrl(params, router, next);
  };
  const allSelected = query.data !== undefined && query.data.length > 0 && selectedIds.length === query.data.length;
  const toggleAll = () => {
    if (!query.data) return;
    writeUrl(params, router, allSelected ? [] : query.data.map((workspace) => workspace.id));
  };

  const triggerLabel = (() => {
    if (query.isLoading) return "加载 Workspace…";
    if (selectedIds.length === 0) return "全部 Workspace";
    if (selectedIds.length === 1) {
      const picked = query.data?.find((workspace) => workspace.id === selectedIds[0]);
      return picked?.name ?? "1 个 Workspace";
    }
    return `${selectedIds.length} 个 Workspace`;
  })();

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            variant="outline"
            disabled={query.isLoading}
            className="h-9 min-w-[180px] justify-between gap-2 px-3"
          >
            <span className="truncate text-body">{triggerLabel}</span>
            <span aria-hidden className="text-caption text-muted-foreground">▾</span>
          </Button>
        }
      />
      <PopoverContent align="start" className="w-72 p-0">
        <div className="flex items-center justify-between border-b border-border px-3 py-2 text-caption text-muted-foreground">
          <span>{query.data ? `${query.data.length} 个 Workspace` : "加载中"}</span>
          <button
            type="button"
            onClick={toggleAll}
            disabled={!query.data || query.data.length === 0}
            className="text-caption text-primary hover:underline disabled:opacity-50"
          >
            {allSelected ? "全部取消" : "全部选择"}
          </button>
        </div>
        <ul className="max-h-72 overflow-y-auto py-1">
          {(query.data ?? []).map((workspace) => {
            const checked = selectedIds.includes(workspace.id);
            return (
              <li key={workspace.id}>
                <label
                  className={cn(
                    "flex cursor-pointer items-center gap-2 px-3 py-1.5 text-body hover:bg-muted/60",
                    checked && "bg-muted/40",
                  )}
                >
                  <Checkbox
                    checked={checked}
                    onCheckedChange={() => toggle(workspace.id)}
                    aria-label={workspace.name}
                  />
                  <span className="flex-1 truncate">{workspace.name}</span>
                  {workspace.default_visible && (
                    <span className="rounded bg-muted px-1.5 py-0.5 text-caption text-muted-foreground">默认</span>
                  )}
                </label>
              </li>
            );
          })}
          {query.data && query.data.length === 0 && (
            <li className="px-3 py-4 text-center text-caption text-muted-foreground">没有可筛选的 Workspace</li>
          )}
        </ul>
        <div className="flex items-center justify-between border-t border-border px-3 py-2">
          <button
            type="button"
            onClick={() => writeUrl(params, router, [])}
            disabled={selectedIds.length === 0}
            className="text-caption text-muted-foreground hover:text-foreground disabled:opacity-50"
          >
            清空
          </button>
          <button
            type="button"
            onClick={() => setOpen(false)}
            className="text-caption text-primary hover:underline"
          >
            完成
          </button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

function parseWorkspaceIds(raw: string | null): string[] | null {
  if (raw === null) return null;
  if (raw === "") return [];
  return raw.split(",").map((id) => id.trim()).filter(Boolean);
}

function writeUrl(
  params: URLSearchParams,
  router: ReturnType<typeof useRouter>,
  next: string[],
): void {
  const url = new URLSearchParams(params);
  if (next.length === 0) url.delete("workspace_id");
  else url.set("workspace_id", next.join(","));
  router.push(`${paths.admin.issues()}${url.size ? `?${url}` : ""}`);
}
