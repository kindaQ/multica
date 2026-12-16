"use client";

import { useMemo, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { instanceIssuesOptions, instanceWorkspacesOptions } from "@multica/core/admin";
import type { InstanceIssueFilters } from "@multica/core/admin";
import { STATUS_CONFIG } from "@multica/core/issues/config";
import { cn } from "@multica/ui/lib/utils";
import { AdminPageHeader } from "../page-header";
import { useAdminWorkspaceAccess } from "./admin-issue-access";
import {
  ADMIN_LANE_GROUPINGS,
  ADMIN_SORTS,
  ADMIN_VIEW_MODES,
  useAdminIssueViewStore,
  type AdminIssueViewMode,
  type AdminIssueSort,
  type AdminLaneGrouping,
} from "./admin-issue-view-store";
import {
  ADMIN_RENDER_CAP,
  buildLanes,
  capIssues,
  sortIssues,
  visibleCategories,
} from "./admin-issue-view-model";
import { AdminIssueBoard } from "./admin-issue-board";
import { AdminIssueList } from "./admin-issue-list";
import { AdminIssueSwimlane } from "./admin-issue-swimlane";
import { AdminIssueTable } from "./admin-issue-table";

/**
 * Instance-admin issue surface: the product's switchable views, read-only and
 * spanning every workspace on the instance.
 *
 * The product `IssueSurface` is not mounted here on purpose — its controller
 * resolves status catalogs, property catalogs, branch cursors and mutations
 * against a single workspace id, which does not exist on this surface. What is
 * reused is the part that is genuinely cross-workspace: the status categories,
 * their presentation config, and the shape of the view switcher.
 */

interface AdminIssueSurfaceProps {
  /** Server-side filters, already normalised from the URL. */
  filters: InstanceIssueFilters;
  /**
   * Rendered between the status-column toggles and the views. The server-side
   * filter form lives here so it shares the page's single header block instead
   * of stacking a second one underneath the surface.
   */
  filtersSlot?: ReactNode;
}

export function AdminIssueSurface({ filters, filtersSlot }: AdminIssueSurfaceProps) {
  const access = useAdminWorkspaceAccess();
  const viewMode = useAdminIssueViewStore((state) => state.viewMode);
  const laneGrouping = useAdminIssueViewStore((state) => state.laneGrouping);
  const sort = useAdminIssueViewStore((state) => state.sort);
  const hiddenStatusCategories = useAdminIssueViewStore((state) => state.hiddenStatusCategories);
  const focusedStatuses = useAdminIssueViewStore((state) => state.focusedStatuses);
  const setViewMode = useAdminIssueViewStore((state) => state.setViewMode);
  const setLaneGrouping = useAdminIssueViewStore((state) => state.setLaneGrouping);
  const setSort = useAdminIssueViewStore((state) => state.setSort);
  const toggleStatusCategory = useAdminIssueViewStore((state) => state.toggleStatusCategory);
  const reset = useAdminIssueViewStore((state) => state.reset);

  const issuesQuery = useQuery(instanceIssuesOptions({
    search: filters.search,
    workspace_id: filters.workspace_id,
    owner_user_id: filters.owner_user_id,
    agent_id: filters.agent_id,
    status: filters.status,
    status_category: filters.status_category,
    task_status: filters.task_status,
    date_from: filters.date_from,
    date_to: filters.date_to,
  }));

  // Only the account grouping needs owner identity, and it comes from the
  // workspace dimension rather than the issue feed.
  const workspacesQuery = useQuery(instanceWorkspacesOptions("", 0, 200));

  const ownerNames = useMemo(() => {
    const map = new Map<string, string>();
    for (const workspace of workspacesQuery.data ?? []) {
      const name = workspace.owner_name || workspace.owner_email;
      if (name) map.set(workspace.id, name);
    }
    return map;
  }, [workspacesQuery.data]);

  const columns = useMemo(
    () => visibleCategories(hiddenStatusCategories, focusedStatuses),
    [hiddenStatusCategories, focusedStatuses],
  );

  // Cap BEFORE bucketing: the cap exists to bound how many cards are laid out,
  // so applying it after the lane/column split would leave the count meaningless.
  const capped = useMemo(
    () => capIssues(issuesQuery.data ?? []),
    [issuesQuery.data],
  );
  const sorted = useMemo(() => sortIssues(capped.issues, sort), [capped.issues, sort]);

  const lanes = useMemo(() => {
    if (viewMode !== "swimlane") return [];
    return buildLanes(
      sorted,
      laneGrouping,
      columns,
      access.writableIds,
      (workspaceId) => ownerNames.get(workspaceId) ?? null,
    );
  }, [sorted, laneGrouping, columns, access.writableIds, ownerNames, viewMode]);

  const loading = issuesQuery.isLoading;

  return (
    <>
      <AdminPageHeader
        title="Issue"
        action={
          <div className="flex w-full flex-wrap items-center justify-end gap-2">
            <SegmentedControl
              label="视图样式"
              options={ADMIN_VIEW_MODES}
              value={viewMode}
              onChange={(value) => setViewMode(value as AdminIssueViewMode)}
            />
            {viewMode === "swimlane" ? (
              <SegmentedControl
                label="泳道维度"
                options={ADMIN_LANE_GROUPINGS}
                value={laneGrouping}
                onChange={(value) => setLaneGrouping(value as AdminLaneGrouping)}
              />
            ) : null}
            {viewMode !== "table" ? (
              <SegmentedControl
                label="排序"
                options={ADMIN_SORTS}
                value={sort}
                onChange={(value) => setSort(value as AdminIssueSort)}
              />
            ) : null}
          </div>
        }
      />

      <StatusFilterBar
        hidden={hiddenStatusCategories}
        onToggle={toggleStatusCategory}
        onReset={reset}
        canReset={hiddenStatusCategories.length > 0 || focusedStatuses.length > 0}
      />

      {filtersSlot ? <div className="mb-3">{filtersSlot}</div> : null}

      {capped.truncated > 0 ? (
        <p className="mb-3 rounded-lg border border-warning/25 bg-warning/10 px-3 py-2 text-caption text-warning">
          当前筛选命中 {capped.total} 条，已按更新时间显示最近 {capped.issues.length} 条，其余{" "}
          {capped.truncated} 条未渲染。收窄筛选条件或改用表格视图查看全量。
        </p>
      ) : null}

      {loading ? (
        <div className="flex min-h-[320px] items-center justify-center text-body text-white/35">
          正在加载…
        </div>
      ) : viewMode === "board" ? (
        <AdminIssueBoard issues={sorted} columns={columns} writableIds={access.writableIds} />
      ) : viewMode === "swimlane" ? (
        <AdminIssueSwimlane lanes={lanes} columns={columns} writableIds={access.writableIds} />
      ) : viewMode === "list" ? (
        <AdminIssueList issues={sorted} writableIds={access.writableIds} />
      ) : (
        <AdminIssueTable issues={sorted} writableIds={access.writableIds} />
      )}
    </>
  );
}

function StatusFilterBar({
  hidden,
  onToggle,
  onReset,
  canReset,
}: {
  hidden: readonly string[];
  onToggle: (category: never) => void;
  onReset: () => void;
  canReset: boolean;
}) {
  return (
    <div className="mb-3 flex flex-wrap items-center gap-1.5">
      <span className="mr-1 text-caption text-white/35">状态列</span>
      {(Object.keys(STATUS_CONFIG) as (keyof typeof STATUS_CONFIG)[]).map((category) => {
        const active = !hidden.includes(category);
        const config = STATUS_CONFIG[category];
        return (
          <button
            key={category}
            type="button"
            aria-pressed={active}
            onClick={() => onToggle(category as never)}
            className={cn(
              "rounded-lg border px-2.5 py-1 text-caption transition-colors",
              active
                ? "border-white/15 bg-white/[0.08] text-white/85"
                : "border-transparent text-white/30 hover:bg-white/[0.04]",
            )}
          >
            <span className={active ? config.iconColor : undefined}>{config.label}</span>
          </button>
        );
      })}
      {canReset ? (
        <button
          type="button"
          onClick={onReset}
          className="rounded-lg px-2 py-1 text-caption text-white/35 transition-colors hover:bg-white/[0.05] hover:text-white/70"
        >
          重置
        </button>
      ) : null}
    </div>
  );
}

function SegmentedControl<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  label: string;
  options: { id: T; label: string }[];
  value: T;
  onChange: (value: T) => void;
}) {
  return (
    <div className="flex items-center gap-2">
      <span className="text-caption text-white/35">{label}</span>
      <div className="flex rounded-lg border border-white/10 bg-black/25 p-0.5">
        {options.map((option) => (
          <button
            key={option.id}
            type="button"
            aria-pressed={value === option.id}
            onClick={() => onChange(option.id)}
            className={cn(
              "rounded-md px-2.5 py-1 text-caption font-medium transition-colors",
              value === option.id
                ? "bg-white/[0.14] text-white"
                : "text-white/45 hover:text-white/80",
            )}
          >
            {option.label}
          </button>
        ))}
      </div>
    </div>
  );
}

export { ADMIN_RENDER_CAP };