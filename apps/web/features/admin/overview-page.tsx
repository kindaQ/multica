"use client";

import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { instanceOverviewOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@multica/ui/components/ui/chart";
import { Activity, Bot, Boxes, ClipboardList, Coins, Users, Workflow } from "lucide-react";
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import { AdminPageHeader } from "./page-header";

const compact = new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 });

export function AdminOverviewPage() {
  const router=useRouter();
  const { data, isLoading } = useQuery(instanceOverviewOptions());
  const c = data?.counts;
  const linkedStats = [
    ["用户", c?.user_count ?? 0, Users, paths.admin.users()], ["Workspace", c?.workspace_count ?? 0, Boxes, paths.admin.workspaces()],
    ["Issue", c?.issue_count ?? 0, ClipboardList, paths.admin.issues()], ["Agent", c?.agent_count ?? 0, Bot, paths.admin.agents()],
    ["Runtime", c?.runtime_count ?? 0, Workflow, paths.admin.runtimes()], ["历史任务", c?.task_count ?? 0, Activity, paths.admin.issues()],
    ["累计 Token", c?.token_count ?? 0, Coins, paths.admin.issues()],
  ] as const;
  return <>
    <AdminPageHeader title="实例总览" description="查看整个 Multica 实例的规模、执行情况和最近 30 天趋势。" />
    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-7">{linkedStats.map(([label, value, Icon, href]) => <Link key={label} href={href} className="group rounded-xl focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"><Card size="sm" className="h-full transition-colors group-hover:bg-muted/40"><CardContent className="flex items-center justify-between"><div><div className="text-caption text-muted-foreground">{label}</div><div className="mt-2 font-heading text-display-sm font-semibold">{isLoading ? "—" : compact.format(value)}</div></div><Icon className="size-5 text-muted-foreground transition-transform group-hover:translate-x-0.5" /></CardContent></Card></Link>)}</div>
    <div className="mt-6 grid gap-6 xl:grid-cols-[minmax(0,2fr)_minmax(260px,1fr)]">
      <Card><CardHeader><CardTitle>任务执行趋势</CardTitle><CardDescription>点击任意日期查看当天有执行记录的 Issue</CardDescription></CardHeader><CardContent><ChartContainer className="h-[330px] w-full aspect-auto cursor-pointer" config={{ task_count: { label: "创建", color: "var(--chart-1)" }, completed_count: { label: "完成", color: "var(--chart-2)" }, failed_count: { label: "失败", color: "var(--chart-5)" } }}><LineChart data={data?.trend ?? []} margin={{ left: 0, right: 12 }} onClick={(state)=>{if(state?.activeLabel)router.push(`${paths.admin.issues()}?task_date=${state.activeLabel}`)}}><CartesianGrid vertical={false} /><XAxis dataKey="day" tickLine={false} axisLine={false} tickFormatter={(v: string) => v.slice(5)} minTickGap={24} /><YAxis tickLine={false} axisLine={false} width={35} /><ChartTooltip content={<ChartTooltipContent />} /><Line type="monotone" dataKey="task_count" stroke="var(--color-task_count)" strokeWidth={2} activeDot={{r:5}} dot={false} /><Line type="monotone" dataKey="completed_count" stroke="var(--color-completed_count)" strokeWidth={2} dot={false} /><Line type="monotone" dataKey="failed_count" stroke="var(--color-failed_count)" strokeWidth={2} dot={false} /></LineChart></ChartContainer></CardContent></Card>
      <Card><CardHeader><CardTitle>任务状态</CardTitle><CardDescription>点击状态查看对应 Issue</CardDescription></CardHeader><CardContent className="space-y-2">{[["正在执行", c?.active_task_count ?? 0,"active"], ["已完成", c?.completed_task_count ?? 0,"completed"], ["失败", c?.failed_task_count ?? 0,"failed"], ["累计 Token", c?.token_count ?? 0,""]].map(([label, value,status]) => <Link key={label as string} href={`${paths.admin.issues()}${status?`?task_status=${status}`:""}`} className="flex items-end justify-between rounded-lg px-2 py-2 transition-colors hover:bg-muted"><span className="text-body text-muted-foreground">{label}</span><span className="font-heading text-title-lg font-semibold">{compact.format(value as number)}</span></Link>)}</CardContent></Card>
    </div>
    <Card className="mt-6"><CardHeader><CardTitle>Issue 创建与完成</CardTitle><CardDescription>完成时间来自首次进入 done 的状态记录；点击日期查看 Issue</CardDescription></CardHeader><CardContent><ChartContainer className="h-[260px] w-full aspect-auto cursor-pointer" config={{created_count:{label:"创建",color:"var(--chart-1)"},completed_count:{label:"完成",color:"var(--chart-2)"}}}><LineChart data={data?.issue_trend??[]} onClick={()=>router.push(paths.admin.issues())}><CartesianGrid vertical={false}/><XAxis dataKey="day" tickLine={false} axisLine={false} tickFormatter={(v:string)=>v.slice(5)}/><YAxis tickLine={false} axisLine={false} width={35}/><ChartTooltip content={<ChartTooltipContent/>}/><Line dataKey="created_count" stroke="var(--color-created_count)" strokeWidth={2} dot={false}/><Line dataKey="completed_count" stroke="var(--color-completed_count)" strokeWidth={2} dot={false}/></LineChart></ChartContainer></CardContent></Card>
  </>;
}
