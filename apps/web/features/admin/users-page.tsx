"use client";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { instanceUsersOptions } from "@multica/core/admin";
import type { InstanceUser } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Badge } from "@multica/ui/components/ui/badge";
import { AdminDate, AdminResourcePage, type AdminColumn } from "./resource-page";
const columns: AdminColumn<InstanceUser>[] = [
  { key: "user", label: "账号", render: (r) => <div><Link href={paths.admin.user(r.id)} className="font-medium hover:underline">{r.name || "未命名"}</Link> {r.is_instance_admin && <Badge variant="secondary" className="ml-1">管理员</Badge>}<div className="text-caption text-muted-foreground">{r.email}</div></div> },
  { key: "workspaces", label: "Workspace", render: (r) => <Link className="font-medium hover:underline" href={`${paths.admin.workspaces()}?user_id=${r.id}&user_name=${encodeURIComponent(r.name || r.email)}`}>{r.workspace_count}</Link> }, { key: "agents", label: "Agent", render: (r) => r.agent_count }, { key: "tasks", label: "Task", render: (r) => <Link className="hover:underline" href={`${paths.admin.issues()}?owner_user_id=${r.id}`}>{r.task_count}</Link> }, {key:"tokens",label:"Token",render:r=><span>{r.token_count.toLocaleString()}</span>},
  { key: "created", label: "注册时间", render: (r) => <AdminDate value={r.created_at} /> },
];
export function AdminUsersPage() { const [search, setSearch] = useState(""); const [page, setPage] = useState(0); const q = useQuery(instanceUsersOptions(search, page * 100)); return <AdminResourcePage title="账号" rows={q.data ?? []} columns={columns} loading={q.isLoading} search={search} onSearch={(v) => { setSearch(v); setPage(0); }} page={page} onPage={setPage} />; }
