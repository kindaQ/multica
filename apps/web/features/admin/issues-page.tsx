"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { instanceIssuesOptions, type InstanceIssue } from "@multica/core/admin";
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
  const [search, setSearch] = useState("");
  const [draft, setDraft] = useState("");
  const [collapsed, setCollapsed] = useState(new Set<string>());
  const workspaceId = params.get("workspace_id") ?? "";
  const query = useQuery(instanceIssuesOptions(search, 0, workspaceId));
  const visible = useMemo(() => flattenTree(query.data ?? [], collapsed), [query.data, collapsed]);

  return <>
    <AdminPageHeader title="Issue" description="按父子关系查看 Issue；任务与 Token 同时给出当前节点和整棵子树口径。" action={
      <form className="flex w-80 gap-2" onSubmit={(event) => { event.preventDefault(); setSearch(draft); }}>
        <div className="relative flex-1"><Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" /><Input value={draft} onChange={(event) => setDraft(event.target.value)} className="pl-9" placeholder="搜索编号或标题" /></div>
        <Button type="submit" variant="outline">查询</Button>
      </form>
    } />
    <Card><CardContent className="overflow-x-auto px-0"><Table>
      <TableHeader><TableRow><TableHead className="px-4">Issue</TableHead><TableHead>状态</TableHead><TableHead>执行 Agent</TableHead><TableHead>直接 Task / Token</TableHead><TableHead>子树 Task / Token</TableHead><TableHead>创建 / 完成</TableHead></TableRow></TableHeader>
      <TableBody>{query.isLoading ? <TableRow><TableCell colSpan={6} className="h-28 text-center">正在加载…</TableCell></TableRow> : visible.length === 0 ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">暂无数据</TableCell></TableRow> : visible.map(({ row, depth, children }) => <TableRow key={row.id}>
        <TableCell className="px-4"><div className="flex items-start" style={{ paddingLeft: `${depth * 20}px` }}>
          {children ? <button className="mr-1 mt-0.5 rounded p-0.5 hover:bg-muted" onClick={() => setCollapsed((old) => { const next = new Set(old); if (next.has(row.id)) next.delete(row.id); else next.add(row.id); return next; })} aria-label={collapsed.has(row.id) ? "展开" : "折叠"}>{collapsed.has(row.id) ? <ChevronRight className="size-4" /> : <ChevronDown className="size-4" />}</button> : <span className="mr-1 w-5" />}
          <div className="max-w-[420px]"><Link href={paths.admin.issue(row.id)} className="font-medium hover:underline">{row.key} {row.title}</Link><div className="text-caption text-muted-foreground">{row.workspace_name}</div></div>
        </div></TableCell>
        <TableCell><AdminStatus value={row.status} /></TableCell>
        <TableCell>{row.agent_id ? <Link href={paths.admin.agent(row.agent_id)} className="hover:underline">{row.agent_name}</Link> : "—"}</TableCell>
        <TableCell><Link href={`${paths.admin.tasks()}?issue_id=${row.id}`} className="hover:underline">{row.direct_task_count.toLocaleString()} / {row.direct_token_count.toLocaleString()}</Link></TableCell>
        <TableCell><Link href={`${paths.admin.tasks()}?issue_id=${row.id}&include_child_issues=true`} className="font-medium hover:underline">{row.subtree_task_count.toLocaleString()} / {row.subtree_token_count.toLocaleString()}</Link></TableCell>
        <TableCell><AdminDate value={row.created_at} /><div className="text-caption"><AdminDate value={row.completed_at} /></div></TableCell>
      </TableRow>)}</TableBody>
    </Table></CardContent></Card>
  </>;
}
