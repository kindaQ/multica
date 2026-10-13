"use client";

import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import { defaultStorage } from "@multica/core/platform";
import type { IssueStatusCategory } from "@multica/core/types";
import { ALL_STATUSES } from "@multica/core/issues/config";

/**
 * View preferences for the instance-admin issue surface.
 *
 * Deliberately its own store rather than a reuse of the product surface's
 * `IssueViewState`. Two reasons, both structural:
 *
 *   - the product store persists through workspace-aware storage, while this
 *     surface is instance-wide and has no workspace to namespace under;
 *   - the shapes genuinely differ. Lane grouping here is workspace / owner /
 *     agent, while the product store's is parent / project / assignee, and most
 *     of the product's filter state (assignee, creator, project, label, custom
 *     property) has no meaning across every workspace on the instance.
 *
 * Only what this surface can actually honour is kept.
 */

export type AdminIssueViewMode = "board" | "list" | "swimlane" | "table";

/** What one swimlane row represents. */
export type AdminLaneGrouping = "workspace" | "owner" | "agent";

export type AdminIssueSort =
  | "updated_desc"
  | "created_desc"
  | "created_asc"
  | "priority"
  | "key";

export const ADMIN_VIEW_MODES: { id: AdminIssueViewMode; label: string }[] = [
  { id: "board", label: "看板" },
  { id: "swimlane", label: "泳道" },
  { id: "list", label: "列表" },
  { id: "table", label: "表格" },
];

export const ADMIN_LANE_GROUPINGS: { id: AdminLaneGrouping; label: string }[] = [
  { id: "workspace", label: "Workspace" },
  { id: "owner", label: "账号" },
  { id: "agent", label: "Agent" },
];

export const ADMIN_SORTS: { id: AdminIssueSort; label: string }[] = [
  { id: "updated_desc", label: "最近更新" },
  { id: "created_desc", label: "最新创建" },
  { id: "created_asc", label: "最早创建" },
  { id: "priority", label: "优先级" },
  { id: "key", label: "编号" },
];

export const ADMIN_STORAGE_KEY = "multica_admin_issue_view";

interface AdminIssueViewState {
  viewMode: AdminIssueViewMode;
  laneGrouping: AdminLaneGrouping;
  sort: AdminIssueSort;
  hiddenStatusCategories: IssueStatusCategory[];
  /** Reads as a selected-status filter; empty means "all columns". */
  focusedStatuses: IssueStatusCategory[];
  setViewMode: (mode: AdminIssueViewMode) => void;
  setLaneGrouping: (grouping: AdminLaneGrouping) => void;
  setSort: (sort: AdminIssueSort) => void;
  toggleStatusCategory: (category: IssueStatusCategory) => void;
  setFocusedStatuses: (categories: IssueStatusCategory[]) => void;
  reset: () => void;
}

const initialState = {
  viewMode: "board" as AdminIssueViewMode,
  laneGrouping: "workspace" as AdminLaneGrouping,
  sort: "updated_desc" as AdminIssueSort,
  hiddenStatusCategories: [] as IssueStatusCategory[],
  focusedStatuses: [] as IssueStatusCategory[],
};

/** Keeps a persisted value inside the shapes this surface can render. */
function normalizeState(value: unknown): Partial<typeof initialState> {
  if (!value || typeof value !== "object") return {};
  const raw = value as Record<string, unknown>;
  const isMode = (item: unknown): item is AdminIssueViewMode =>
    ADMIN_VIEW_MODES.some((mode) => mode.id === item);
  const isGrouping = (item: unknown): item is AdminLaneGrouping =>
    ADMIN_LANE_GROUPINGS.some((grouping) => grouping.id === item);
  const isSort = (item: unknown): item is AdminIssueSort =>
    ADMIN_SORTS.some((sort) => sort.id === item);
  const isCategory = (item: unknown): item is IssueStatusCategory =>
    ALL_STATUSES.includes(item as IssueStatusCategory);
  return {
    ...(isMode(raw.viewMode) ? { viewMode: raw.viewMode } : {}),
    ...(isGrouping(raw.laneGrouping) ? { laneGrouping: raw.laneGrouping } : {}),
    ...(isSort(raw.sort) ? { sort: raw.sort } : {}),
    ...(Array.isArray(raw.hiddenStatusCategories)
      ? { hiddenStatusCategories: raw.hiddenStatusCategories.filter(isCategory) }
      : {}),
    ...(Array.isArray(raw.focusedStatuses)
      ? { focusedStatuses: raw.focusedStatuses.filter(isCategory) }
      : {}),
  };
}

export const useAdminIssueViewStore = create<AdminIssueViewState>()(
  persist(
    (set) => ({
      ...initialState,
      setViewMode: (viewMode) => set({ viewMode }),
      setLaneGrouping: (laneGrouping) => set({ laneGrouping }),
      setSort: (sort) => set({ sort }),
      toggleStatusCategory: (category) => set((state) => ({
        hiddenStatusCategories: state.hiddenStatusCategories.includes(category)
          ? state.hiddenStatusCategories.filter((item) => item !== category)
          : [...state.hiddenStatusCategories, category],
      })),
      setFocusedStatuses: (focusedStatuses) => set({ focusedStatuses }),
      reset: () => set(initialState),
    }),
    {
      name: ADMIN_STORAGE_KEY,
      storage: createJSONStorage(() => defaultStorage),
      version: 1,
      partialize: ({ viewMode, laneGrouping, sort, hiddenStatusCategories, focusedStatuses }) =>
        ({ viewMode, laneGrouping, sort, hiddenStatusCategories, focusedStatuses }),
      merge: (persisted, current) => ({ ...current, ...normalizeState(persisted) }),
    },
  ),
);