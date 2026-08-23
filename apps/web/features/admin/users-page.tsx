"use client";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { instanceUsersOptions } from "@multica/core/admin";
import type { InstanceUser } from "@multica/core/admin";
import { Badge } from "@multica/ui/components/ui/badge";
import { AdminDate, AdminResourcePage, type AdminColumn } from "./resource-page";
const columns: AdminColumn<InstanceUser>[] = [
  { key: "user", label: "账号", render: (r) => <div><div className="font-medium">{r.name || "未命名"} {r.is_instance_admin && <Badge variant="secondary" className="ml-1">管理员</Badge>}</div><div className="text-caption text-muted-foreground">{r.email}</div></div> },
  { key: "workspaces", label: "Workspace", render: (r) => r.workspace_count }, { key: "agents", label: "Agent", render: (r) => r.agent_count }, { key: "tasks", label: "历史任务", render: (r) => r.task_count },
  { key: "created", label: "注册时间", render: (r) => <AdminDate value={r.created_at} /> },
];
export function AdminUsersPage() { const [search, setSearch] = useState(""); const [page, setPage] = useState(0); const q = useQuery(instanceUsersOptions(search, page * 100)); return <AdminResourcePage title="账号" description="实例内全部用户及其工作空间和执行记录。" rows={q.data ?? []} columns={columns} loading={q.isLoading} search={search} onSearch={(v) => { setSearch(v); setPage(0); }} page={page} onPage={setPage} />; }
