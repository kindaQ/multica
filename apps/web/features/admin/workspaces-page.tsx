"use client";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { instanceWorkspacesOptions } from "@multica/core/admin";
import type { InstanceWorkspace } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { AdminDate, AdminResourcePage, type AdminColumn } from "./resource-page";
const columns: AdminColumn<InstanceWorkspace>[] = [
  { key: "workspace", label: "Workspace", render: (r) => <div><Link href={paths.admin.workspace(r.id)} className="font-medium hover:underline">{r.name}</Link><div className="text-caption text-muted-foreground">/{r.slug} · {r.issue_prefix}</div></div> },
  { key: "members", label: "成员", render: (r) => r.member_count }, { key: "agents", label: "Agent", render: (r) => r.agent_count }, { key: "issues", label: "Issue", render: (r) => <Link href={`${paths.admin.issues()}?workspace_id=${r.id}`} className="hover:underline">{r.issue_count}</Link> }, { key: "runtimes", label: "Runtime", render: (r) => r.runtime_count }, { key: "tasks", label: "任务", render: (r) => <Link href={`${paths.admin.issues()}?workspace_id=${r.id}`} className="hover:underline">{r.task_count}</Link> }, {key:"tokens",label:"Token",render:r=>r.token_count.toLocaleString()}, { key: "updated", label: "最近更新", render: (r) => <AdminDate value={r.updated_at} /> },
];
export function AdminWorkspacesPage() { const [search, setSearch] = useState(""); const [page, setPage] = useState(0); const q = useQuery(instanceWorkspacesOptions(search, page * 100)); return <AdminResourcePage title="Workspace" description="查看实例内全部 Workspace 的资源规模与任务量。" rows={q.data ?? []} columns={columns} loading={q.isLoading} search={search} onSearch={(v) => { setSearch(v); setPage(0); }} page={page} onPage={setPage} />; }
