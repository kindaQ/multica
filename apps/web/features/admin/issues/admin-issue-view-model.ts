import { statusCategoryOfKey } from "@multica/core/issues";
import { PRIORITY_ORDER } from "@multica/core/issues/config";
import { ALL_STATUSES } from "@multica/core/issues/config";
import type { IssueStatusCategory } from "@multica/core/types";
import type { InstanceIssue } from "@multica/core/admin";
import type { AdminIssueSort, AdminLaneGrouping } from "./admin-issue-view-store";

/**
 * Pure shaping of the instance-admin issue feed into board / swimlane buckets.
 *
 * No DOM and no React, so the grouping and ordering rules — the parts most
 * likely to regress silently — are testable in a node environment.
 */

/**
 * One row of the swimlane board: a grouping bucket plus its per-status cells.
 *
 * `cells` holds only the categories actually visible to this admin; a lane
 * whose issues all sit in a hidden category therefore renders empty rather
 * than being dropped.
 */
export interface AdminLane {
  /** Stable identity for React keys and lane ordering. */
  key: string;
  title: string;
  /** Secondary line under the lane title (owner name, workspace slug, …). */
  subtitle: string;
  /** Whether every issue in this lane lives in a workspace the admin may edit. */
  /** False for lanes that mix, so the badge degrades to a warning rather than
   *  falsely promising editability. */
  fullyWritable: boolean;
  /** Any issue in the lane at all — drives the lane header count. */
  total: number;
  cells: Map<IssueStatusCategory, InstanceIssue[]>;
}

/** Which columns this admin sees, and in what order. */
export function visibleCategories(
  hidden: readonly IssueStatusCategory[],
  focused: readonly IssueStatusCategory[],
): IssueStatusCategory[] {
  const selected = focused.length > 0 ? new Set(focused) : null;
  return ALL_STATUSES.filter((category) =>
    !hidden.includes(category) && (selected === null || selected.has(category)));
}

/**
 * Buckets an issue into its board column.
 *
 * The admin feed carries the raw status key and no category. A built-in key IS
 * its category, so `statusCategoryOfKey` is exact for every workspace that
 * defines no custom statuses; a custom key falls back to `todo`. That fallback
 * is the deliberate consequence of not adding `status_category` to the admin
 * endpoint: a card in a possibly-wrong column is recoverable, a card in no
 * column at all is invisible.
 */
export function columnOf(issue: Pick<InstanceIssue, "status">): IssueStatusCategory {
  return statusCategoryOfKey(issue.status);
}

const PRIORITY_RANK = new Map(PRIORITY_ORDER.map((priority, index) => [priority, index]));

/** Keys sort by number, so `ISSUE-9` precedes `ISSUE-10` rather than after it. */
function compareKeys(left: InstanceIssue, right: InstanceIssue): number {
  const leftMatch = left.key.match(/-(\d+)$/);
  const rightMatch = right.key.match(/-(\d+)$/);
  const leftNumber = leftMatch ? Number(leftMatch[1]) : Number.MAX_SAFE_INTEGER;
  const rightNumber = rightMatch ? Number(rightMatch[1]) : Number.MAX_SAFE_INTEGER;
  return leftNumber - rightNumber;
}

function time(value: string | null): number {
  if (!value) return 0;
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? 0 : parsed;
}

export function sortIssues(
  issues: readonly InstanceIssue[],
  sort: AdminIssueSort,
): InstanceIssue[] {
  const sorted = [...issues];
  switch (sort) {
    case "created_desc":
      sorted.sort((a, b) => time(b.created_at) - time(a.created_at));
      break;
    case "created_asc":
      sorted.sort((a, b) => time(a.created_at) - time(b.created_at));
      break;
    case "priority":
      sorted.sort((a, b) => {
        const left = PRIORITY_RANK.get(a.priority as never) ?? PRIORITY_RANK.size;
        const right = PRIORITY_RANK.get(b.priority as never) ?? PRIORITY_RANK.size;
        return left - right || compareKeys(a, b);
      });
      break;
    case "key":
      sorted.sort(compareKeys);
      break;
    case "updated_desc":
    default:
      sorted.sort((a, b) => time(b.updated_at) - time(a.updated_at));
      break;
  }
  return sorted;
}

/** workspace id → owner label, for the account grouping. */
export type OwnerLookup = (workspaceId: string) => string | null;

const UNASSIGNED = {
  agent: { key: "agent:__none__", title: "未分配 Agent", subtitle: "" },
  owner: { key: "owner:__none__", title: "未归属账号", subtitle: "" },
} as const;

/**
 * Builds swimlane rows.
 *
 * `writableIds` decides the per-lane editability badge. It is checked against
 * the lane's issues rather than derived from the lane key, because the account
 * grouping in particular can land several workspaces under one owner.
 */
export function buildLanes(
  issues: readonly InstanceIssue[],
  grouping: AdminLaneGrouping,
  columns: readonly IssueStatusCategory[],
  writableIds: ReadonlySet<string>,
  ownerOf: OwnerLookup,
): AdminLane[] {
  const buckets = new Map<string, { title: string; subtitle: string; issues: InstanceIssue[] }>();

  for (const issue of issues) {
    let key: string;
    let title: string;
    let subtitle: string;
    if (grouping === "workspace") {
      key = `workspace:${issue.workspace_id}`;
      title = issue.workspace_name || issue.workspace_slug;
      subtitle = issue.workspace_slug;
    } else if (grouping === "owner") {
      const owner = ownerOf(issue.workspace_id);
      key = owner ? `owner:${owner}` : UNASSIGNED.owner.key;
      title = owner ?? UNASSIGNED.owner.title;
      subtitle = issue.workspace_name;
    } else {
      key = issue.agent_id ? `agent:${issue.agent_id}` : UNASSIGNED.agent.key;
      title = issue.agent_id ? issue.agent_name || "未命名 Agent" : UNASSIGNED.agent.title;
      subtitle = issue.workspace_name;
    }

    const bucket = buckets.get(key);
    if (bucket) bucket.issues.push(issue);
    else buckets.set(key, { title, subtitle, issues: [issue] });
  }

  const lanes: AdminLane[] = [];
  for (const [key, bucket] of buckets) {
    const cells = new Map<IssueStatusCategory, InstanceIssue[]>();
    let total = 0;
    for (const category of columns) {
      const inColumn = bucket.issues.filter((issue) => columnOf(issue) === category);
      cells.set(category, inColumn);
      total += inColumn.length;
    }
    lanes.push({
      key,
      title: bucket.title,
      subtitle: bucket.subtitle,
      fullyWritable: bucket.issues.every((issue) => writableIds.has(issue.workspace_id)),
      total,
      cells,
    });
  }

  // Busiest lane first: a board whose first rows are empty says nothing, and a
  // mixed workspace has no single "correct" alphabetical position anyway.
  lanes.sort((a, b) => b.total - a.total || a.title.localeCompare(b.title));
  return lanes;
}

/**
 * Caps how many issues any one view renders.
 *
 * The admin issue query returns every match with no LIMIT, so an unfiltered
 * instance can hand back thousands of rows. Board and swimlane lay every card
 * into a cell, so the cap is applied once, here, and the truncation is always
 * reported rather than silently dropping rows.
 */
export const ADMIN_RENDER_CAP = 600;

export interface CappedIssues {
  issues: InstanceIssue[];
  truncated: number;
  total: number;
}

export function capIssues(
  issues: readonly InstanceIssue[],
  cap: number = ADMIN_RENDER_CAP,
): CappedIssues {
  if (issues.length <= cap) {
    return { issues: [...issues], truncated: 0, total: issues.length };
  }
  return { issues: issues.slice(0, cap), truncated: issues.length - cap, total: issues.length };
}