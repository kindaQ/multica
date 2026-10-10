"use client";

import Link from "next/link";
import { Eye, ShieldAlert } from "lucide-react";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import { STATUS_CONFIG } from "@multica/core/issues/config";
import { paths } from "@multica/core/paths";
import type { InstanceIssue } from "@multica/core/admin";
import { AdminDate } from "../resource-page";
import { adminIssueHref } from "./admin-issue-card";
import { columnOf } from "./admin-issue-view-model";

/**
 * Instance-admin flat list: one row per issue, no hierarchy.
 *
 * The product list view groups by status into collapsible sections and offers
 * inline editing; both are dropped here because this surface is cross-workspace
 * and read-only. The parent/child shape is still legible through the existing
 * admin table view.
 */

export interface AdminIssueListProps {
  issues: readonly InstanceIssue[];
  writableIds: ReadonlySet<string>;
}

export function AdminIssueList({ issues, writableIds }: AdminIssueListProps) {
  if (issues.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center text-body text-white/35">
        暂无匹配的 Issue
      </div>
    );
  }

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
              Agent
            </TableHead>
            <TableHead className="text-micro font-semibold uppercase tracking-[0.08em] text-white/40">
              Task / Token
            </TableHead>
            <TableHead className="text-micro font-semibold uppercase tracking-[0.08em] text-white/40">
              更新
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {issues.map((issue) => {
            const writable = writableIds.has(issue.workspace_id);
            // The feed carries the raw status key; the column it renders in is
            // the category that key resolves to. Show the raw key too whenever it
            // differs, so a custom status is still identifiable by name.
            const category = columnOf(issue);
            const config = STATUS_CONFIG[category];
            const isCustomStatus = issue.status !== category;
            return (
              <TableRow key={issue.id} className="border-white/[0.07] hover:bg-white/[0.04]">
                <TableCell className="px-4 py-3">
                  <Link
                    href={adminIssueHref(issue, writable)}
                    className={`max-w-[420px] font-medium hover:underline ${
                      writable ? "cursor-pointer text-white/90" : "cursor-default text-white/70"
                    }`}
                  >
                    <span className="font-mono text-caption text-white/45">{issue.key}</span>{" "}
                    {issue.title}
                  </Link>
                </TableCell>
                <TableCell>
                  <span className={`inline-flex items-center gap-1.5 text-body ${config.iconColor}`}>
                    {writable ? null : <Eye className="size-3 text-white/30" aria-label="只读" />}
                    {config.label}
                  </span>
                  {isCustomStatus ? (
                    <div className="mt-0.5 font-mono text-micro text-white/30">{issue.status}</div>
                  ) : null}
                </TableCell>
                <TableCell>
                  <Link
                    href={paths.admin.workspace(issue.workspace_id)}
                    className="inline-flex items-center gap-1 text-body text-white/70 hover:underline"
                  >
                    {writable ? null : <ShieldAlert className="size-3 text-white/30" aria-hidden />}
                    <span className="truncate">{issue.workspace_name}</span>
                  </Link>
                </TableCell>
                <TableCell className="text-body text-white/70">
                  {issue.agent_name || "—"}
                </TableCell>
                <TableCell className="font-mono text-body text-white/60">
                  {issue.direct_task_count} / {issue.direct_token_count}
                </TableCell>
                <TableCell>
                  <AdminDate value={issue.updated_at} />
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}