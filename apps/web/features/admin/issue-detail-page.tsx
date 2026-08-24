"use client";

import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { instanceIssueTasksOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import { ArrowUpRight, Wrench } from "lucide-react";
import { AdminDimensionDetailPage } from "./dimension-detail-page";
import { AdminDate, AdminStatus } from "./resource-page";
import { formatDuration } from "./task-format";

export function AdminIssueDetailPage({ id }: { id: string }) {
  const query = useQuery(instanceIssueTasksOptions(id));
  return <>
    <AdminDimensionDetailPage resource="issues" id={id} />
    <Card id="tasks" className="mt-6 scroll-mt-20 overflow-hidden border-border/80 shadow-sm">
      <CardHeader className="border-b border-border/60 bg-muted/20"><CardTitle>Task 执行记录</CardTitle><CardDescription>每一行对应一次 Agent 调度；点击 Task 查看 Token、时长和工具调用。</CardDescription></CardHeader>
      <CardContent className="overflow-x-auto px-0"><Table>
        <TableHeader><TableRow><TableHead className="px-4">Task</TableHead><TableHead>状态</TableHead><TableHead>Agent / Runtime</TableHead><TableHead>工具调用</TableHead><TableHead>Token</TableHead><TableHead>总时长</TableHead><TableHead>开始 / 完成</TableHead></TableRow></TableHeader>
        <TableBody>{query.isLoading ? <TableRow><TableCell colSpan={7} className="h-28 text-center">正在加载…</TableCell></TableRow> : (query.data?.length ?? 0) === 0 ? <TableRow><TableCell colSpan={7} className="h-28 text-center text-muted-foreground">暂无 Task</TableCell></TableRow> : query.data?.map(task => <TableRow key={task.id}>
          <TableCell className="px-4"><Link href={paths.admin.issueTask(id, task.id)} className="group flex items-center gap-1 font-mono text-caption font-medium hover:underline">{task.id.slice(0, 8)}<ArrowUpRight className="size-3 text-muted-foreground transition-transform group-hover:translate-x-0.5" /></Link><div className="mt-1 text-micro text-muted-foreground">{task.providers || "—"}</div></TableCell>
          <TableCell><AdminStatus value={task.status} /></TableCell>
          <TableCell><Link href={paths.admin.agent(task.agent_id)} className="font-medium hover:underline">{task.agent_name}</Link><div className="text-caption text-muted-foreground">{task.runtime_name}</div></TableCell>
          <TableCell><Link href={paths.admin.issueTaskTools(id, task.id)} className="inline-flex items-center gap-1.5 font-medium hover:underline"><Wrench className="size-3.5 text-brand" />{task.tool_call_count.toLocaleString()}</Link><div className="text-micro text-muted-foreground">{task.tool_result_count} 条结果</div></TableCell>
          <TableCell className="font-mono">{task.token_count.toLocaleString()}</TableCell>
          <TableCell className="font-mono">{formatDuration(task.duration_ms)}</TableCell>
          <TableCell><AdminDate value={task.started_at ?? task.created_at} /><div className="text-caption text-muted-foreground"><AdminDate value={task.completed_at} /></div></TableCell>
        </TableRow>)}</TableBody>
      </Table></CardContent>
    </Card>
  </>;
}
