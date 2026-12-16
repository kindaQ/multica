"use client";

import { useMemo, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { instanceUsersOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent } from "@multica/ui/components/ui/card";
import { Input } from "@multica/ui/components/ui/input";
import { Search } from "@multica/ui/icons";
import { AdminIssueSurface } from "./issues/admin-issue-surface";
import { AdminWorkspaceFilter } from "./issues/admin-workspace-filter";

/**
 * Instance-admin issue page.
 *
 * The filter bar stays URL-driven — deep links from the overview dashboard
 * (running / completed / failed task, workspace drill-down, trend-day click)
 * all land here with their parameters, so the filters below and the view
 * surface share one source of truth: the query string.
 */
export function AdminIssuesPage() {
  const params = useSearchParams();
  const router = useRouter();
  const [draft, setDraft] = useState(() => ({
    search: params.get("search") ?? "",
    // workspace_id is now a comma-separated list owned by AdminWorkspaceFilter
    // (rendered inline as the second cell of this filter form), not by this
    // form. Reading it here would be a third place to keep in sync.
    owner_user_id: params.get("owner_user_id") ?? "",
    date_from: params.get("date_from") ?? "",
    date_to: params.get("date_to") ?? "",
  }));

  const filters = useMemo(() => {
    const workspaceRaw = params.get("workspace_id");
    const workspaceIds = workspaceRaw ? workspaceRaw.split(",").map((id) => id.trim()).filter(Boolean) : [];
    return {
      search: params.get("search") || undefined,
      workspace_id: workspaceIds.length > 0 ? workspaceIds : undefined,
      owner_user_id: params.get("owner_user_id") || undefined,
      agent_id: params.get("agent_id") || undefined,
      runtime_id: params.get("runtime_id") || undefined,
      status: params.get("status") || undefined,
      status_category: params.get("status_category") || undefined,
      task_status: params.get("task_status") || undefined,
      task_date: params.get("task_date") || undefined,
      date_from: params.get("date_from") || undefined,
      date_to: params.get("date_to") || undefined,
    };
  }, [params]);

  const users = useQuery(instanceUsersOptions("", 0));

  const applyFilters = (nextDraft = draft) => {
    // Only the keys this form owns are rewritten; parameters owned by the
    // dashboard's deep links (task_status, task_date, agent_id, runtime_id)
    // and the workspace multi-select (workspace_id) are carried through untouched.
    const next = new URLSearchParams(params);
    for (const key of ["search", "owner_user_id", "date_from", "date_to"]) {
      const value = nextDraft[key as keyof typeof nextDraft];
      if (value) next.set(key, value);
      else next.delete(key);
    }
    router.push(`${paths.admin.issues()}${next.size ? `?${next}` : ""}`);
  };

  return <AdminIssueSurface filters={filters} filtersSlot={
    <Card>
      <CardContent>
        <form
          className="grid gap-3 lg:grid-cols-[minmax(220px,1.4fr)_minmax(180px,1fr)_minmax(170px,1fr)_150px_150px_auto]"
          onSubmit={(event) => {
            event.preventDefault();
            applyFilters();
          }}
        >
          <div className="relative">
            <Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={draft.search}
              onChange={(event) => setDraft({ ...draft, search: event.target.value })}
              className="pl-9"
              placeholder="搜索编号或标题"
            />
          </div>
          <AdminWorkspaceFilter />
          <select
            aria-label="Owner"
            className="h-9 rounded-md border border-input bg-background px-3 text-body"
            value={draft.owner_user_id}
            onChange={(event) => setDraft({ ...draft, owner_user_id: event.target.value })}
          >
            <option value="">全部 Owner</option>
            {(users.data ?? []).map((row) => (
              <option key={row.id} value={row.id}>{row.name || row.email}</option>
            ))}
          </select>
          <Input
            type="date"
            aria-label="开始日期"
            value={draft.date_from}
            onChange={(event) => setDraft({ ...draft, date_from: event.target.value })}
          />
          <Input
            type="date"
            aria-label="结束日期"
            value={draft.date_to}
            onChange={(event) => setDraft({ ...draft, date_to: event.target.value })}
          />
          <div className="flex gap-2">
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                const next = { ...draft, date_from: "", date_to: "" };
                setDraft(next);
                applyFilters(next);
              }}
            >
              全部时间
            </Button>
            <Button type="submit" variant="outline">查询</Button>
          </div>
        </form>
      </CardContent>
    </Card>
  } />;
}