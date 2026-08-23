"use client";

import { useQuery } from "@tanstack/react-query";
import { instanceOverviewOptions } from "@multica/core/admin";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@multica/ui/components/ui/chart";
import { Activity, Bot, Boxes, ClipboardList, Users, Workflow } from "lucide-react";
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import { AdminPageHeader } from "./page-header";

const compact = new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 });

export function AdminOverviewPage() {
  const { data, isLoading } = useQuery(instanceOverviewOptions());
  const c = data?.counts;
  const stats = [
    ["用户", c?.user_count ?? 0, Users], ["Workspace", c?.workspace_count ?? 0, Boxes],
    ["Issue", c?.issue_count ?? 0, ClipboardList], ["Agent", c?.agent_count ?? 0, Bot],
    ["Runtime", c?.runtime_count ?? 0, Workflow], ["历史任务", c?.task_count ?? 0, Activity],
  ] as const;
  return <>
    <AdminPageHeader title="实例总览" description="查看整个 Multica 实例的规模、执行情况和最近 30 天趋势。" />
    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-6">{stats.map(([label, value, Icon]) => <Card key={label} size="sm"><CardContent className="flex items-center justify-between"><div><div className="text-caption text-muted-foreground">{label}</div><div className="mt-2 font-heading text-display-sm font-semibold">{isLoading ? "—" : compact.format(value)}</div></div><Icon className="size-5 text-muted-foreground" /></CardContent></Card>)}</div>
    <div className="mt-6 grid gap-6 xl:grid-cols-[minmax(0,2fr)_minmax(260px,1fr)]">
      <Card><CardHeader><CardTitle>任务执行趋势</CardTitle><CardDescription>最近 30 天创建、完成和失败的 Agent Task</CardDescription></CardHeader><CardContent><ChartContainer className="h-[330px] w-full aspect-auto" config={{ task_count: { label: "创建", color: "var(--chart-1)" }, completed_count: { label: "完成", color: "var(--chart-2)" }, failed_count: { label: "失败", color: "var(--chart-5)" } }}><LineChart data={data?.trend ?? []} margin={{ left: 0, right: 12 }}><CartesianGrid vertical={false} /><XAxis dataKey="day" tickLine={false} axisLine={false} tickFormatter={(v: string) => v.slice(5)} minTickGap={24} /><YAxis tickLine={false} axisLine={false} width={35} /><ChartTooltip content={<ChartTooltipContent />} /><Line type="monotone" dataKey="task_count" stroke="var(--color-task_count)" strokeWidth={2} dot={false} /><Line type="monotone" dataKey="completed_count" stroke="var(--color-completed_count)" strokeWidth={2} dot={false} /><Line type="monotone" dataKey="failed_count" stroke="var(--color-failed_count)" strokeWidth={2} dot={false} /></LineChart></ChartContainer></CardContent></Card>
      <Card><CardHeader><CardTitle>任务状态</CardTitle><CardDescription>全量历史任务汇总</CardDescription></CardHeader><CardContent className="space-y-5">{[["正在执行", c?.active_task_count ?? 0], ["已完成", c?.completed_task_count ?? 0], ["失败", c?.failed_task_count ?? 0], ["累计 Token", c?.token_count ?? 0]].map(([label, value]) => <div key={label as string} className="flex items-end justify-between"><span className="text-body text-muted-foreground">{label}</span><span className="font-heading text-title-lg font-semibold">{compact.format(value as number)}</span></div>)}</CardContent></Card>
    </div>
  </>;
}
