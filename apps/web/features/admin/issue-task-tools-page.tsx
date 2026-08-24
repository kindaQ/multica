"use client";

import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { instanceIssueTaskOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import { ArrowLeft, Braces, Terminal, Wrench, type LucideIcon } from "lucide-react";
import { AdminPageHeader } from "./page-header";
import { AdminDate } from "./resource-page";

function renderInput(input: unknown) {
  if (input == null) return "—";
  try { return JSON.stringify(input, null, 2); } catch { return String(input); }
}

export function AdminIssueTaskToolsPage({ issueId, taskId }: { issueId: string; taskId: string }) {
  const query = useQuery(instanceIssueTaskOptions(issueId, taskId));
  const detail = query.data;
  const unique = detail?.tool_metrics.length ?? 0;
  const calls = detail?.task.tool_call_count ?? 0;
  const results = detail?.task.tool_result_count ?? 0;
  const coverage = calls > 0 ? Math.min(100, results / calls * 100) : 0;
  const summaryCards: Array<[string, number | string, LucideIcon]> = [["调用次数",calls,Wrench],["执行结果",results,Terminal],["工具种类",unique,Braces],["结果覆盖率",`${coverage.toFixed(1)}%`,Terminal]];
  return <>
    <AdminPageHeader title="工具调用" description={`Task ${taskId.slice(0, 8)} 的工具统计、输入参数和执行结果。`} action={<Button variant="outline" size="sm" render={<Link href={paths.admin.issueTask(issueId, taskId)} />}><ArrowLeft className="size-3.5" />返回 Task</Button>} />
    <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">{summaryCards.map(([label,value,Icon])=><Card key={label} className="border-border/80 shadow-sm"><CardContent className="flex items-center justify-between p-4"><div><div className="text-caption text-muted-foreground">{label}</div><div className="mt-2 font-heading text-title-lg font-semibold">{typeof value === "number" ? value.toLocaleString() : value}</div></div><Icon className="size-4 text-brand" /></CardContent></Card>)}</div>
    <Card className="mt-6 overflow-hidden border-border/80 shadow-sm"><CardHeader className="border-b border-border/60 bg-muted/20"><CardTitle>按工具汇总</CardTitle><CardDescription>当前 Runtime 未持久化统一成功标记，因此这里只展示调用量和结果覆盖情况。</CardDescription></CardHeader><CardContent className="overflow-x-auto px-0"><Table><TableHeader><TableRow><TableHead className="px-4">工具</TableHead><TableHead>调用次数</TableHead><TableHead>结果数</TableHead><TableHead>结果覆盖率</TableHead></TableRow></TableHeader><TableBody>{(detail?.tool_metrics.length??0)===0?<TableRow><TableCell colSpan={4} className="h-24 text-center text-muted-foreground">暂无工具调用</TableCell></TableRow>:detail?.tool_metrics.map(row=><TableRow key={row.tool}><TableCell className="px-4 font-mono font-medium">{row.tool}</TableCell><TableCell>{row.call_count.toLocaleString()}</TableCell><TableCell>{row.result_count.toLocaleString()}</TableCell><TableCell>{row.call_count?`${Math.min(100,row.result_count/row.call_count*100).toFixed(1)}%`:"—"}</TableCell></TableRow>)}</TableBody></Table></CardContent></Card>
    <Card className="mt-6 overflow-hidden border-border/80 shadow-sm"><CardHeader className="border-b border-border/60 bg-muted/20"><CardTitle>调用明细</CardTitle><CardDescription>按 Runtime 上报顺序展示；输出最多保留 8192 个字符并经过敏感信息脱敏。</CardDescription></CardHeader><CardContent className="space-y-3 pt-4">{(detail?.tool_messages.length??0)===0?<div className="py-12 text-center text-body text-muted-foreground">暂无调用明细</div>:detail?.tool_messages.map(message=><div key={`${message.seq}-${message.type}`} className="rounded-xl border border-border/70 bg-card p-3"><div className="mb-2 flex flex-wrap items-center justify-between gap-2"><div className="flex items-center gap-2"><span className={`rounded-md px-2 py-0.5 font-mono text-micro ${message.type==="tool_use"?"bg-brand/10 text-brand":"bg-success/10 text-success"}`}>{message.type}</span><span className="font-mono text-body font-medium">{message.tool||"未命名工具"}</span><span className="font-mono text-micro text-muted-foreground">#{message.seq}</span></div><AdminDate value={message.created_at}/></div>{message.type==="tool_use"?<pre className="max-h-72 overflow-auto whitespace-pre-wrap rounded-lg bg-muted/60 p-3 font-mono text-caption">{renderInput(message.input)}</pre>:<pre className="max-h-96 overflow-auto whitespace-pre-wrap rounded-lg bg-muted/60 p-3 font-mono text-caption">{message.output||"（无输出）"}</pre>}</div>)}</CardContent></Card>
  </>;
}
