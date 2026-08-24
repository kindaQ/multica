"use client";

import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { instanceIssueTaskOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { ArrowLeft, Wrench } from "lucide-react";
import { AdminPageHeader } from "./page-header";
import { AdminDate, AdminStatus } from "./resource-page";
import { formatDuration } from "./task-format";

const compact = new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 });

export function AdminIssueTaskDetailPage({ issueId, taskId }: { issueId: string; taskId: string }) {
  const query = useQuery(instanceIssueTaskOptions(issueId, taskId));
  const task = query.data?.task;
  return <>
    <AdminPageHeader title={`Task ${taskId.slice(0, 8)}`} description="一次 Agent 调度的资源消耗、运行时长和工具使用。" action={<div className="flex gap-2"><Button variant="outline" size="sm" render={<Link href={paths.admin.issue(issueId)} />}><ArrowLeft className="size-3.5" />返回 Issue</Button><Button size="sm" render={<Link href={paths.admin.issueTaskTools(issueId, taskId)} />}><Wrench className="size-3.5" />工具调用 {task?.tool_call_count ?? 0}</Button></div>} />
    <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">{[
      ["状态", task ? <AdminStatus key="status" value={task.status} /> : "—"],
      ["Token", task ? compact.format(task.token_count) : "—"],
      ["总时长", task ? formatDuration(task.duration_ms) : "—"],
      ["工具调用", task ? task.tool_call_count.toLocaleString() : "—"],
    ].map(([label, value]) => <Card key={label as string} className="border-border/80 shadow-sm"><CardContent className="p-4"><div className="text-caption text-muted-foreground">{label}</div><div className="mt-2 font-heading text-title-lg font-semibold">{value}</div></CardContent></Card>)}</div>
    <div className="mt-6 grid gap-6 xl:grid-cols-2">
      <Card className="border-border/80 shadow-sm"><CardHeader><CardTitle>执行信息</CardTitle></CardHeader><CardContent className="grid gap-4 sm:grid-cols-2">{[
        ["Agent", task?.agent_name || "—"], ["Runtime", task?.runtime_name || "—"], ["Owner", task?.owner_name || "—"], ["Provider", task?.providers || "—"], ["Model", task?.models || "—"], ["创建时间", task ? <AdminDate key="created" value={task.created_at} /> : "—"], ["开始时间", task ? <AdminDate key="started" value={task.started_at} /> : "—"], ["完成时间", task ? <AdminDate key="completed" value={task.completed_at} /> : "—"],
      ].map(([label, value]) => <div key={label as string}><div className="text-caption text-muted-foreground">{label}</div><div className="mt-1 break-words text-body font-medium">{value}</div></div>)}</CardContent></Card>
      <Card className="border-border/80 shadow-sm"><CardHeader><CardTitle>Token 构成</CardTitle><CardDescription>按 Task 的全部模型用量汇总</CardDescription></CardHeader><CardContent className="grid grid-cols-2 gap-5">{[["输入",task?.input_tokens??0],["输出",task?.output_tokens??0],["缓存读取",task?.cache_read_tokens??0],["缓存写入",task?.cache_write_tokens??0]].map(([label,value])=><div key={label as string}><div className="text-caption text-muted-foreground">{label}</div><div className="mt-1 font-mono text-title-lg">{compact.format(value as number)}</div></div>)}</CardContent></Card>
    </div>
    {(task?.error || task?.failure_reason) && <Card className="mt-6 border-destructive/30"><CardHeader><CardTitle>失败信息</CardTitle></CardHeader><CardContent><pre className="whitespace-pre-wrap text-body text-destructive">{task.failure_reason || task.error}</pre></CardContent></Card>}
    <Card className="mt-6 border-border/80 shadow-sm"><CardHeader><CardTitle>模型用量</CardTitle></CardHeader><CardContent>{(query.data?.usage.length ?? 0) === 0 ? <div className="text-body text-muted-foreground">暂无用量记录</div> : <div className="space-y-3">{query.data?.usage.map(row=><div key={`${row.provider}/${row.model}`} className="grid gap-2 rounded-xl border border-border/70 p-3 sm:grid-cols-[minmax(180px,1fr)_repeat(4,auto)]"><div><div className="font-medium">{row.provider}</div><div className="text-caption text-muted-foreground">{row.model}</div></div><div className="text-caption">输入 <span className="font-mono">{row.input_tokens.toLocaleString()}</span></div><div className="text-caption">输出 <span className="font-mono">{row.output_tokens.toLocaleString()}</span></div><div className="text-caption">缓存读 <span className="font-mono">{row.cache_read_tokens.toLocaleString()}</span></div><div className="text-caption">缓存写 <span className="font-mono">{row.cache_write_tokens.toLocaleString()}</span></div></div>)}</div>}</CardContent></Card>
  </>;
}
