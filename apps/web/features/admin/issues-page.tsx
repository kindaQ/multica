"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { instanceIssuesOptions, instanceUsersOptions, instanceWorkspacesOptions, type InstanceIssue, type InstanceIssueFilters } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent } from "@multica/ui/components/ui/card";
import { Input } from "@multica/ui/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import { ChevronDown, ChevronRight, Search } from "lucide-react";
import { AdminPageHeader } from "./page-header";
import { AdminDate, AdminStatus } from "./resource-page";

function flattenTree(rows: InstanceIssue[], collapsed: Set<string>) {
  const byParent = new Map<string, InstanceIssue[]>();
  const ids = new Set(rows.map((row) => row.id));
  for (const row of rows) {
    const parent = row.parent_issue_id && ids.has(row.parent_issue_id) ? row.parent_issue_id : "root";
    byParent.set(parent, [...(byParent.get(parent) ?? []), row]);
  }
  const result: Array<{ row: InstanceIssue; depth: number; children: boolean }> = [];
  const walk = (parent: string, depth: number) => {
    for (const row of byParent.get(parent) ?? []) {
      const children = (byParent.get(row.id)?.length ?? 0) > 0;
      result.push({ row, depth, children });
      if (children && !collapsed.has(row.id)) walk(row.id, depth + 1);
    }
  };
  walk("root", 0);
  return result;
}

export function AdminIssuesPage() {
  const params = useSearchParams();
  const router = useRouter();
  const [draft, setDraft] = useState(() => ({
    search: params.get("search") ?? "",
    workspace_id: params.get("workspace_id") ?? "",
    owner_user_id: params.get("owner_user_id") ?? "",
    date_from: params.get("date_from") ?? "",
    date_to: params.get("date_to") ?? "",
  }));
  const [collapsed, setCollapsed] = useState(new Set<string>());
  const filters: InstanceIssueFilters = {
    search: params.get("search") || undefined,
    workspace_id: params.get("workspace_id") || undefined,
    owner_user_id: params.get("owner_user_id") || undefined,
    agent_id: params.get("agent_id") || undefined,
    runtime_id: params.get("runtime_id") || undefined,
    status: params.get("status") || undefined,
    task_status: params.get("task_status") || undefined,
    task_date: params.get("task_date") || undefined,
    date_from: params.get("date_from") || undefined,
    date_to: params.get("date_to") || undefined,
  };
  const query = useQuery(instanceIssuesOptions(filters));
  const workspaces = useQuery(instanceWorkspacesOptions("", 0));
  const users = useQuery(instanceUsersOptions("", 0));
  const visible = useMemo(() => flattenTree(query.data ?? [], collapsed), [query.data, collapsed]);

  const applyFilters = (nextDraft = draft) => {
    const next = new URLSearchParams(params);
    for (const [key, value] of Object.entries(nextDraft)) {
      if (value) next.set(key, value); else next.delete(key);
    }
    router.push(`${paths.admin.issues()}${next.size ? `?${next}` : ""}`);
  };

  return <>
    <AdminPageHeader title="Issue" description="按父子关系查看 Issue；Task 和 Token 归属于执行 Agent 的 Owner。" />
    <Card className="mb-5"><CardContent><form className="grid gap-3 lg:grid-cols-[minmax(220px,1.4fr)_minmax(170px,1fr)_minmax(170px,1fr)_150px_150px_auto]" onSubmit={(event) => { event.preventDefault(); applyFilters(); }}>
      <div className="relative"><Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" /><Input value={draft.search} onChange={(event) => setDraft({...draft,search:event.target.value})} className="pl-9" placeholder="搜索编号或标题" /></div>
      <select className="h-9 rounded-md border border-input bg-background px-3 text-body" value={draft.workspace_id} onChange={event=>setDraft({...draft,workspace_id:event.target.value})}><option value="">全部 Workspace</option>{(workspaces.data??[]).map(row=><option key={row.id} value={row.id}>{row.name}</option>)}</select>
      <select className="h-9 rounded-md border border-input bg-background px-3 text-body" value={draft.owner_user_id} onChange={event=>setDraft({...draft,owner_user_id:event.target.value})}><option value="">全部 Owner</option>{(users.data??[]).map(row=><option key={row.id} value={row.id}>{row.name||row.email}</option>)}</select>
      <Input type="date" aria-label="开始日期" value={draft.date_from} onChange={event=>setDraft({...draft,date_from:event.target.value})} />
      <Input type="date" aria-label="结束日期" value={draft.date_to} onChange={event=>setDraft({...draft,date_to:event.target.value})} />
      <div className="flex gap-2"><Button type="button" variant="ghost" onClick={()=>{const next={...draft,date_from:"",date_to:""};setDraft(next);applyFilters(next);}}>全部时间</Button><Button type="submit" variant="outline">查询</Button></div>
    </form></CardContent></Card>
    <Card><CardContent className="overflow-x-auto px-0"><Table>
      <TableHeader><TableRow><TableHead className="px-4">Issue</TableHead><TableHead>状态</TableHead><TableHead>执行 Agent</TableHead><TableHead>直接 Task / Token</TableHead><TableHead>子树 Task / Token</TableHead><TableHead>创建 / 完成</TableHead></TableRow></TableHeader>
      <TableBody>{query.isLoading ? <TableRow><TableCell colSpan={6} className="h-28 text-center">正在加载…</TableCell></TableRow> : visible.length === 0 ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">暂无数据</TableCell></TableRow> : visible.map(({ row, depth, children }) => <TableRow key={row.id}>
        <TableCell className="px-4"><div className="flex items-start" style={{ paddingLeft: `${depth * 20}px` }}>
          {children ? <button className="mr-1 mt-0.5 rounded p-0.5 hover:bg-muted" onClick={() => setCollapsed((old) => { const next = new Set(old); if (next.has(row.id)) next.delete(row.id); else next.add(row.id); return next; })} aria-label={collapsed.has(row.id) ? "展开" : "折叠"}>{collapsed.has(row.id) ? <ChevronRight className="size-4" /> : <ChevronDown className="size-4" />}</button> : <span className="mr-1 w-5" />}
          <div className="max-w-[420px]"><Link href={paths.admin.issue(row.id)} className="font-medium hover:underline">{row.key} {row.title}</Link><div className="text-caption text-muted-foreground">{row.workspace_name}</div></div>
        </div></TableCell>
        <TableCell><AdminStatus value={row.status} /></TableCell>
        <TableCell>{row.agent_id ? <Link href={paths.admin.agent(row.agent_id)} className="hover:underline">{row.agent_name}</Link> : "—"}</TableCell>
        <TableCell>{row.direct_task_count.toLocaleString()} / {row.direct_token_count.toLocaleString()}</TableCell>
        <TableCell className="font-medium">{row.subtree_task_count.toLocaleString()} / {row.subtree_token_count.toLocaleString()}</TableCell>
        <TableCell><AdminDate value={row.created_at} /><div className="text-caption"><AdminDate value={row.completed_at} /></div></TableCell>
      </TableRow>)}</TableBody>
    </Table></CardContent></Card>
  </>;
}
