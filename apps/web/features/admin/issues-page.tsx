"use client";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { instanceIssuesOptions } from "@multica/core/admin";
import type { InstanceIssue } from "@multica/core/admin";
import { AdminDate, AdminResourcePage, AdminStatus, type AdminColumn } from "./resource-page";
const columns: AdminColumn<InstanceIssue>[] = [
  { key: "issue", label: "Issue", render: (r) => <div className="max-w-[440px]"><div className="font-medium">#{r.number} {r.title}</div><div className="text-caption text-muted-foreground">{r.workspace_name} · {r.workspace_slug}</div></div> },
  { key: "status", label: "状态", render: (r) => <AdminStatus value={r.status} /> }, { key: "priority", label: "优先级", render: (r) => r.priority }, { key: "agent", label: "执行 Agent", render: (r) => r.agent_name || "—" }, { key: "tasks", label: "任务数", render: (r) => r.task_count }, { key: "updated", label: "最近更新", render: (r) => <AdminDate value={r.updated_at} /> },
];
export function AdminIssuesPage() { const [search, setSearch] = useState(""); const [page, setPage] = useState(0); const q = useQuery(instanceIssuesOptions(search, page * 100)); return <AdminResourcePage title="Issue" description="跨 Workspace 查看全部 Issue、状态和执行次数。" rows={q.data ?? []} columns={columns} loading={q.isLoading} search={search} onSearch={(v) => { setSearch(v); setPage(0); }} page={page} onPage={setPage} />; }
