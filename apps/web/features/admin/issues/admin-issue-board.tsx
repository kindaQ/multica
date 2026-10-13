"use client";

import { STATUS_CONFIG } from "@multica/core/issues/config";
import type { IssueStatusCategory } from "@multica/core/types";
import type { InstanceIssue } from "@multica/core/admin";
import { AdminIssueCard } from "./admin-issue-card";
import { columnOf } from "./admin-issue-view-model";

/**
 * Instance-admin board: one column per status category, every workspace's issues
 * in the same column.
 *
 * Visually mirrors the product board (fixed column width, sticky header, column
 * tint per category) but drops drag-and-drop, per-column pagination and the
 * create affordance — the admin API has no write endpoint behind any of them.
 */

const COLUMN_WIDTH = 280;
const COLUMN_GAP = 16;

export interface AdminIssueBoardProps {
  issues: readonly InstanceIssue[];
  columns: readonly IssueStatusCategory[];
  writableIds: ReadonlySet<string>;
}

export function AdminIssueBoard({ issues, columns, writableIds }: AdminIssueBoardProps) {
  const buckets = new Map<IssueStatusCategory, InstanceIssue[]>();
  for (const category of columns) buckets.set(category, []);
  for (const issue of issues) buckets.get(columnOf(issue))?.push(issue);

  return (
    <div
      className="flex min-h-0 flex-1 gap-4 overflow-x-auto pb-2"
      style={{ columnGap: `${COLUMN_GAP}px` }}
    >
      {columns.map((category) => {
        const config = STATUS_CONFIG[category];
        const columnIssues = buckets.get(category) ?? [];
        return (
          <section
            key={category}
            aria-label={`${config.label} 列`}
            className={`flex shrink-0 flex-col rounded-xl ${config.columnBg}`}
            style={{ width: COLUMN_WIDTH }}
          >
            <header className="flex items-center justify-between gap-2 px-3 pb-2 pt-3">
              <span className={`text-body font-medium ${config.iconColor}`}>{config.label}</span>
              <span className="rounded-full bg-black/25 px-1.5 py-0.5 text-micro font-medium tabular-nums text-white/55">
                {columnIssues.length}
              </span>
            </header>
            <div className="min-h-[120px] flex-1 space-y-2 px-1.5 pb-2">
              {columnIssues.length === 0 ? (
                <p className="py-6 text-center text-caption text-white/25">暂无 Issue</p>
              ) : (
                columnIssues.map((issue) => (
                  <AdminIssueCard
                    key={issue.id}
                    issue={issue}
                    writable={writableIds.has(issue.workspace_id)}
                  />
                ))
              )}
            </div>
          </section>
        );
      })}
    </div>
  );
}