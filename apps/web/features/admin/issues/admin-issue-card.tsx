"use client";

import Link from "next/link";
import { ArrowUpRight, Eye, ShieldAlert } from "lucide-react";
import { paths } from "@multica/core/paths";
import { PRIORITY_CONFIG } from "@multica/core/issues/config";
import type { IssuePriority } from "@multica/core/types";
import type { InstanceIssue } from "@multica/core/admin";

/**
 * Read-only issue card for the instance-admin board and swimlane.
 *
 * Two things distinguish it from the product card: it never mounts a drag
 * handle, a picker or an action menu (there is no admin-side write endpoint to
 * drive them), and its link target depends on whether the signed-in account
 * belongs to the issue's workspace.
 */

const compact = new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 });

export interface AdminIssueCardProps {
  issue: InstanceIssue;
  /** Whether the admin belongs to this issue's workspace. */
  writable: boolean;
  /** Hide the workspace line when the surrounding lane already names it. */
  showWorkspace?: boolean;
}

export function adminIssueHref(issue: InstanceIssue, writable: boolean): string {
  // Writable → the product page, where the full editing surface lives.
  // Otherwise → the admin detail page, which has no mutation affordances.
  return writable
    ? paths.workspace(issue.workspace_slug).issueDetail(issue.id)
    : paths.admin.issue(issue.id);
}

export function AdminIssueCard({ issue, writable, showWorkspace = true }: AdminIssueCardProps) {
  const priority = PRIORITY_CONFIG[issue.priority as IssuePriority];
  const href = adminIssueHref(issue, writable);

  return (
    <Link
      href={href}
      // Read-only lanes get the default cursor rather than the pointer, so the
      // card never promises an interaction it will not offer.
      className={`group block rounded-xl border border-white/[0.09] bg-white/[0.045] p-3 transition-colors hover:border-white/20 hover:bg-white/[0.08] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring ${
        writable ? "cursor-pointer" : "cursor-default"
      }`}
    >
      <div className="flex items-start justify-between gap-2">
        <span className="font-mono text-micro text-white/45">{issue.key}</span>
        {writable ? (
          <ArrowUpRight className="size-3.5 shrink-0 text-white/25 transition-transform group-hover:translate-x-0.5" />
        ) : (
          <Eye className="size-3.5 shrink-0 text-white/25" aria-label="只读" />
        )}
      </div>

      <div className="mt-1.5 line-clamp-2 text-body font-medium leading-snug text-white/90">
        {issue.title}
      </div>

      <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
        {priority && priority.bars > 0 ? (
          <span className={`rounded px-1.5 py-0.5 text-micro font-medium ${priority.badgeBg} ${priority.badgeText}`}>
            {priority.label}
          </span>
        ) : null}
        {issue.agent_name ? (
          <span className="max-w-[9rem] truncate rounded bg-white/[0.07] px-1.5 py-0.5 text-micro text-white/55">
            {issue.agent_name}
          </span>
        ) : null}
        {issue.direct_task_count > 0 ? (
          <span className="rounded bg-white/[0.07] px-1.5 py-0.5 font-mono text-micro text-white/45">
            {compact.format(issue.direct_task_count)} Task · {compact.format(issue.direct_token_count)}
          </span>
        ) : null}
      </div>

      {showWorkspace ? (
        <div className="mt-2 flex items-center gap-1.5 text-micro text-white/35">
          {writable ? null : <ShieldAlert className="size-3 shrink-0" aria-hidden />}
          <span className="truncate">{issue.workspace_name}</span>
        </div>
      ) : null}
    </Link>
  );
}