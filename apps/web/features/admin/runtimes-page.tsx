"use client";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { instanceRuntimesOptions } from "@multica/core/admin";
import type { InstanceRuntime } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { AdminDate, AdminResourcePage, AdminStatus, type AdminColumn } from "./resource-page";
const columns: AdminColumn<InstanceRuntime>[] = [
  { key: "runtime", label: "Runtime", render: (r) => <div><Link href={paths.admin.runtime(r.id)} className="font-medium hover:underline">{r.name}</Link><div className="text-caption text-muted-foreground">{r.workspace_name} · {r.workspace_slug}</div></div> },
  { key: "status", label: "状态", render: (r) => <AdminStatus value={r.status} /> }, { key: "provider", label: "Provider", render: (r) => r.provider }, { key: "owner", label: "Owner", render: (r) => r.owner_id?<Link href={paths.admin.user(r.owner_id)} className="hover:underline">{r.owner_name||"未命名"}</Link>:"—" }, { key: "agents", label: "Agent", render: (r) => r.agent_count }, { key: "tasks", label: "任务", render: (r) => <Link href={`${paths.admin.issues()}?runtime_id=${r.id}`} className="hover:underline">{r.task_count}</Link> }, {key:"tokens",label:"Token",render:r=>r.token_count.toLocaleString()}, { key: "seen", label: "最后在线", render: (r) => <AdminDate value={r.last_seen_at} /> },
];
export function AdminRuntimesPage() { const [search, setSearch] = useState(""); const [page, setPage] = useState(0); const q = useQuery(instanceRuntimesOptions(search, page * 100)); return <AdminResourcePage title="Runtime" description="查看实例内运行环境、在线状态和承载的 Agent。" rows={q.data ?? []} columns={columns} loading={q.isLoading} search={search} onSearch={(v) => { setSearch(v); setPage(0); }} page={page} onPage={setPage} />; }
