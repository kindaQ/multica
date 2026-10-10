"use client";

import Link from "next/link";
import { useMemo, useState } from "react";
import { ChevronDown, ChevronRight, ShieldAlert } from "lucide-react";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import type { InstanceIssue } from "@multica/core/admin";
import { AdminDate, AdminStatus } from "../resource-page";
import { adminIssueHref } from "./admin-issue-card";

/**
 * Instance-admin table: the existing tree-shaped issue table, now fed by the
 * shared surface rather than owning its own query.
 *
 * Tree shape is preserved here — and only here — because the parent/child
 * hierarchy is the one thing the flat list view cannot express, and this is the
 * view an admin reaches for when auditing a single change.
 */

interface FlatRow {
  row: InstanceIssue;
  depth: number;
  hasChildren: boolean;
}

export function flattenIssueTree(rows: readonly InstanceIssue[], collapsed: ReadonlySet<string>): FlatRow[] {
  const byParent = new Map<string, InstanceIssue[]>();
  const ids = new Set(rows.map((row) => row.id));
  for (const row of rows) {
    // A parent outside the filtered result set keeps its children at the root
    // rather than dropping them, so narrowing a filter never hides work.
    const parent = row.parent_issue_id && ids.has(row.parent_issue_id) ? row.parent_issue_id : "root";
    const bucket = byParent.get(parent);
    if (bucket) bucket.push(row);
    else byParent.set(parent, [row]);
  }

  const flat: FlatRow[] = [];
  const walk = (parent: string, depth: number) => {
    for (const row of byParent.get(parent) ?? []) {
      const hasChildren = (byParent.get(row.id)?.length ?? 0) > 0;
      flat.push({ row, depth, hasChildren });
      if (hasChildren && !collapsed.has(row.id)) walk(row.id, depth + 1);
    }
  };
  walk("root", 0);
  return flat;
}

export function AdminIssueTable({
  issues,
  writableIds,
}: {
  issues: readonly InstanceIssue[];
  writableIds: ReadonlySet<string>;
}) {
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const flat = useMemo(() => flattenIssueTree(issues, collapsed), [issues, collapsed]);

  const toggle = (id: string) => {
    setCollapsed((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  return (
    <div className="min-h-0 flex-1 overflow-auto rounded-xl border border-white/[0.09]">
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead className="px-4 text-micro font-semibold uppercase tracking-[0.08em] text-white/40">
              Issue
            </TableHead>
            <TableHead className="text-micro font-semibold uppercase tracking-[0.08em] text-white/40">
              状态
            </TableHead>
            <TableHead className="text-micro font-semibold uppercase tracking-[0.08em] text-white/40">
              Workspace
            </TableHead>
            <TableHead className="text-micro font-semibold uppercase tracking-[0.08em] text-white/40">
              执行 Agent
            </TableHead>
            <TableHead className="text-micro font-semibold uppercase tracking-[0.08em] text-white/40">
              Task / Token
            </TableHead>
            <TableHead className="text-micro font-semibold uppercase tracking-[0.08em] text-white/40">
              创建 / 完成
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {flat.length === 0 ? (
            <TableRow>
              <TableCell colSpan={6} className="h-28 text-center text-white/35">
                暂无数据
              </TableCell>
            </TableRow>
          ) : (
            flat.map(({ row, depth, hasChildren }) => {
              const writable = writableIds.has(row.workspace_id);
              return (
                <TableRow key={row.id} className="border-white/[0.07] hover:bg-white/[0.04]">
                  <TableCell className="px-4 py-2.5">
                    <div className="flex items-start" style={{ paddingLeft: `${depth * 20}px` }}>
                      {hasChildren ? (
                        <button
                          type="button"
                          className="mr-1 mt-0.5 rounded p-0.5 text-white/45 hover:bg-white/10"
                          onClick={() => toggle(row.id)}
                          aria-label={collapsed.has(row.id) ? "展开" : "折叠"}
                        >
                          {collapsed.has(row.id) ? (
                            <ChevronRight className="size-3.5" />
                          ) : (
                            <ChevronDown className="size-3.5" />
                          )}
                        </button>
                      ) : (
                        <span className="mr-1 w-5" />
                      )}
                      <Link
                        href={adminIssueHref(row, writable)}
                        className={`max-w-[420px] font-medium hover:underline ${
                          writable ? "cursor-pointer text-white/90" : "cursor-default text-white/70"
                        }`}
                      >
                        <span className="font-mono text-caption text-white/45">{row.key}</span>{" "}
                        {row.title}
                      </Link>
                    </div>
                  </TableCell>
                  <TableCell>
                    <AdminStatus value={row.status} />
                  </TableCell>
                  <TableCell>
                    <span className="inline-flex items-center gap-1 text-body text-white/70">
                      {writable ? null : <ShieldAlert className="size-3 text-white/30" aria-hidden />}
                      <span className="truncate">{row.workspace_name}</span>
                    </span>
                  </TableCell>
                  <TableCell className="text-body text-white/70">{row.agent_name || "—"}</TableCell>
                  <TableCell className="font-mono text-body text-white/60">
                    {row.direct_task_count} / {row.direct_token_count}
                  </TableCell>
                  <TableCell>
                    <AdminDate value={row.created_at} />
                    <div className="text-caption">
                      <AdminDate value={row.completed_at} />
                    </div>
                  </TableCell>
                </TableRow>
              );
            })
          )}
        </TableBody>
      </Table>
    </div>
  );
}