"use client";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { instanceAgentsOptions } from "@multica/core/admin";
import type { InstanceAgent } from "@multica/core/admin";
import { AdminDate, AdminResourcePage, AdminStatus, type AdminColumn } from "./resource-page";
function ActivitySparkline({ values }: { values: number[] }) { const max = Math.max(1, ...values); const points = values.map((v, i) => `${(i / Math.max(1, values.length - 1)) * 110},${28 - (v / max) * 24}`).join(" "); return <svg width="110" height="32" viewBox="0 0 110 32" role="img" aria-label="最近 30 天任务趋势"><polyline points={points} fill="none" stroke="currentColor" strokeWidth="2" className="text-primary" /></svg>; }
const columns: AdminColumn<InstanceAgent>[] = [
  { key: "agent", label: "Agent", render: (r) => <div><div className="font-medium">{r.name}</div><div className="text-caption text-muted-foreground">{r.workspace_name} · {r.workspace_slug}</div></div> },
  { key: "status", label: "状态", render: (r) => <AdminStatus value={r.status} /> }, { key: "owner", label: "Owner", render: (r) => r.owner_name || "—" }, { key: "runtime", label: "Runtime", render: (r) => r.runtime_name }, { key: "tasks", label: "完成 / 总任务", render: (r) => <span>{r.completed_task_count} / {r.task_count}</span> }, { key: "activity", label: "30 天曲线", render: (r) => <ActivitySparkline values={r.activity_30d} /> }, { key: "updated", label: "最近更新", render: (r) => <AdminDate value={r.updated_at} /> },
];
export function AdminAgentsPage() { const [search, setSearch] = useState(""); const [page, setPage] = useState(0); const q = useQuery(instanceAgentsOptions(search, page * 100)); return <AdminResourcePage title="Agent" description="查看所有 Agent 的归属、Runtime 和历史任务量。" rows={q.data ?? []} columns={columns} loading={q.isLoading} search={search} onSearch={(v) => { setSearch(v); setPage(0); }} page={page} onPage={setPage} />; }
