"use client";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { instanceWorkspacesOptions } from "@multica/core/admin";
import type { InstanceWorkspace } from "@multica/core/admin";
import { AdminDate, AdminResourcePage, type AdminColumn } from "./resource-page";
const columns: AdminColumn<InstanceWorkspace>[] = [
  { key: "workspace", label: "Workspace", render: (r) => <div><div className="font-medium">{r.name}</div><div className="text-caption text-muted-foreground">/{r.slug} · {r.issue_prefix}</div></div> },
  { key: "members", label: "成员", render: (r) => r.member_count }, { key: "agents", label: "Agent", render: (r) => r.agent_count }, { key: "issues", label: "Issue", render: (r) => r.issue_count }, { key: "runtimes", label: "Runtime", render: (r) => r.runtime_count }, { key: "tasks", label: "任务", render: (r) => r.task_count }, { key: "updated", label: "最近更新", render: (r) => <AdminDate value={r.updated_at} /> },
];
export function AdminWorkspacesPage() { const [search, setSearch] = useState(""); const [page, setPage] = useState(0); const q = useQuery(instanceWorkspacesOptions(search, page * 100)); return <AdminResourcePage title="Workspace" description="查看实例内全部 Workspace 的资源规模与任务量。" rows={q.data ?? []} columns={columns} loading={q.isLoading} search={search} onSearch={(v) => { setSearch(v); setPage(0); }} page={page} onPage={setPage} />; }
