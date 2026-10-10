"use client";

import { Eye, ShieldAlert } from "lucide-react";
import { STATUS_CONFIG } from "@multica/core/issues/config";
import type { IssueStatusCategory } from "@multica/core/types";
import type { AdminLane } from "./admin-issue-view-model";
import { AdminIssueCard } from "./admin-issue-card";

/**
 * Instance-admin swimlane: one row per grouping bucket, cells across the
 * status categories.
 *
 * Shares the product swimlane's geometry (280px cells, 16px gutters, sticky
 * lane header, per-category tint) without its lane dragging — moving an issue
 * between lanes would be a write, and there is no admin write endpoint.
 */

const COLUMN_WIDTH = 280;
const COLUMN_GAP = 16;
const LANE_HEADER_WIDTH = 208;

export interface AdminIssueSwimlaneProps {
  lanes: readonly AdminLane[];
  columns: readonly IssueStatusCategory[];
  writableIds: ReadonlySet<string>;
}

export function AdminIssueSwimlane({ lanes, columns, writableIds }: AdminIssueSwimlaneProps) {
  if (lanes.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center text-body text-white/35">
        暂无匹配的 Issue
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-auto">
      {/* Column header rail. Stays put while lanes scroll under it, so the
          category labels never scroll away from the cells they describe. */}
      <div className="sticky top-0 z-20 flex bg-[#080b0a]/92 pb-2 backdrop-blur-sm">
        <div className="shrink-0" style={{ width: LANE_HEADER_WIDTH }} />
        <div className="flex" style={{ columnGap: `${COLUMN_GAP}px` }}>
          {columns.map((category) => {
            const config = STATUS_CONFIG[category];
            return (
              <div key={category} className="shrink-0 px-1" style={{ width: COLUMN_WIDTH }}>
                <span className={`text-body font-medium ${config.iconColor}`}>{config.label}</span>
              </div>
            );
          })}
        </div>
      </div>

      {lanes.map((lane) => (
        <section
          key={lane.key}
          className="flex border-t border-white/[0.07] py-2 first:border-t-0"
          aria-label={`${lane.title} 泳道`}
        >
          <div
            className="sticky left-0 z-10 shrink-0 bg-[#080b0a]/92 pr-3 backdrop-blur-sm"
            style={{ width: LANE_HEADER_WIDTH }}
          >
            <div className="flex items-center gap-1.5">
              <span className="truncate text-body font-medium text-white/85" title={lane.title}>
                {lane.title}
              </span>
              {lane.fullyWritable ? null : (
                <Eye className="size-3 shrink-0 text-white/30" aria-label="只读泳道" />
              )}
            </div>
            <div className="mt-0.5 flex items-center gap-1.5">
              <span className="truncate text-micro text-white/35" title={lane.subtitle}>
                {lane.subtitle}
              </span>
              <span className="shrink-0 rounded-full bg-white/[0.07] px-1.5 py-px text-micro tabular-nums text-white/45">
                {lane.total}
              </span>
            </div>
            {!lane.fullyWritable ? (
              <div className="mt-1 flex items-center gap-1 text-micro text-white/30">
                <ShieldAlert className="size-2.5 shrink-0" aria-hidden />
                仅可查看
              </div>
            ) : null}
          </div>

          <div className="flex" style={{ columnGap: `${COLUMN_GAP}px` }}>
            {columns.map((category) => {
              const config = STATUS_CONFIG[category];
              const cell = lane.cells.get(category) ?? [];
              return (
                <div
                  key={category}
                  className={`shrink-0 space-y-2 rounded-lg px-1 py-0.5 ${config.columnBg}`}
                  style={{ width: COLUMN_WIDTH }}
                >
                  {cell.length === 0 ? (
                    <div className="py-3 text-center text-caption text-white/20">—</div>
                  ) : (
                    cell.map((issue) => (
                      <AdminIssueCard
                        key={issue.id}
                        issue={issue}
                        writable={writableIds.has(issue.workspace_id)}
                        // The lane header already names the workspace in the
                        // default grouping; repeating it per card is noise.
                        showWorkspace={false}
                      />
                    ))
                  )}
                </div>
              );
            })}
          </div>
        </section>
      ))}
    </div>
  );
}