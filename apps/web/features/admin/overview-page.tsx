"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { instanceOverviewOptions, instanceWorkspacesOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@multica/ui/components/ui/chart";
import { Activity, AlertTriangle, ArrowUpRight, Bot, Boxes, CheckCircle2, ClipboardList, Coins, Users, Workflow, Wrench, type LucideIcon } from "lucide-react";
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import { InstanceResourceDeck, type InstanceMetricCard } from "./instance-resource-deck";
import { AdminPageHeader } from "./page-header";

const compact = new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 });
const glassPanelClass = "relative border-white/[0.12] bg-[linear-gradient(145deg,rgba(255,255,255,.075),rgba(255,255,255,.018))] shadow-[inset_0_1px_0_rgba(255,255,255,.11),inset_0_-1px_0_rgba(255,255,255,.025),0_20px_55px_rgba(0,0,0,.26)] backdrop-blur-xl before:pointer-events-none before:absolute before:-left-14 before:-top-24 before:h-[220%] before:w-16 before:rotate-[24deg] before:bg-gradient-to-r before:from-transparent before:via-white/[0.045] before:to-transparent";
const glassHeaderClass = "border-b border-white/[0.08] bg-[linear-gradient(100deg,rgba(255,255,255,.055),rgba(255,255,255,.012)_58%,transparent)]";

export function AdminOverviewPage() {
  const router = useRouter();
  const [workspaceMetric, setWorkspaceMetric] = useState<"issues" | "tokens">("issues");
  const { data, isLoading } = useQuery(instanceOverviewOptions());
  const { data: workspaceRanking = [], isLoading: workspacesLoading } = useQuery(instanceWorkspacesOptions("", 0, 10, workspaceMetric));
  const c = data?.counts;
  const tools = data?.tool_analytics;
  const linkedStats: Array<[string, number, LucideIcon, string]> = [
    ["正在执行", c?.running_task_count ?? 0, Activity, `${paths.admin.issues()}?task_status=running`],
    ["已完成 Task", c?.completed_task_count ?? 0, CheckCircle2, `${paths.admin.issues()}?task_status=completed`],
    ["失败 Task", c?.failed_task_count ?? 0, AlertTriangle, `${paths.admin.issues()}?task_status=failed`],
    ["工具调用", tools?.summary.call_count ?? 0, Wrench, paths.admin.issues()],
  ];
  const runningIssuesHref = `${paths.admin.issues()}?task_status=running`;
  const statusRows: Array<[string, number, string, LucideIcon]> = [
    ["运行中 Agent", c?.running_agent_count ?? 0, `${paths.admin.agents()}?task_status=running`, Bot],
    ["运行中 Issue", c?.running_issue_count ?? 0, runningIssuesHref, ClipboardList],
    ["运行中 Task", c?.running_task_count ?? 0, runningIssuesHref, Activity],
    ["已完成 Task", c?.completed_task_count ?? 0, `${paths.admin.issues()}?task_status=completed`, CheckCircle2],
    ["失败 Task", c?.failed_task_count ?? 0, `${paths.admin.issues()}?task_status=failed`, AlertTriangle],
    ["累计 Token", c?.token_count ?? 0, paths.admin.issues(), Coins],
  ];
  const metricCards: InstanceMetricCard[] = [
    { id: "users", title: "账号数量", value: compact.format(c?.user_count ?? 0), status: "账号总量", meta: `${compact.format(c?.workspace_count ?? 0)} 个 Workspace`, href: paths.admin.users(), icon: Users, accent: "bg-rose-400" },
    { id: "workspaces", title: "Workspace 数量", value: compact.format(c?.workspace_count ?? 0), status: "团队空间", meta: `${compact.format(c?.user_count ?? 0)} 个账号`, href: paths.admin.workspaces(), icon: Boxes, accent: "bg-cyan-400" },
    { id: "issues", title: "Issue 数量", value: compact.format(c?.issue_count ?? 0), status: `${compact.format(c?.running_issue_count ?? 0)} 个运行中`, meta: `${compact.format(c?.task_count ?? 0)} 个 Task`, href: paths.admin.issues(), icon: ClipboardList, accent: "bg-violet-400" },
    { id: "agents", title: "Agent 数量", value: compact.format(c?.agent_count ?? 0), status: `${compact.format(c?.running_agent_count ?? 0)} 个运行中`, meta: `${compact.format(c?.runtime_count ?? 0)} 个 Runtime`, href: paths.admin.agents(), icon: Bot, accent: "bg-amber-400" },
    { id: "runtimes", title: "Runtime 数量", value: compact.format(c?.runtime_count ?? 0), status: "运行环境", meta: `${compact.format(c?.agent_count ?? 0)} 个 Agent`, href: paths.admin.runtimes(), icon: Workflow, accent: "bg-sky-400" },
    { id: "tasks", title: "Task 数量", value: compact.format(c?.task_count ?? 0), status: `${compact.format(c?.running_task_count ?? 0)} 个运行中`, meta: `${compact.format(c?.completed_task_count ?? 0)} 个已完成`, href: paths.admin.issues(), icon: Activity, accent: "bg-orange-400" },
    { id: "tokens", title: "Token 用量", value: compact.format(c?.token_count ?? 0), status: "累计消耗", meta: `${compact.format(tools?.summary.call_count ?? 0)} 次工具调用`, href: paths.admin.issues(), icon: Coins, accent: "bg-emerald-400" },
  ];
  const workspaceRankingMax = Math.max(1, ...workspaceRanking.map((workspace) => workspaceMetric === "issues" ? workspace.issue_count : workspace.token_count));

  return <>
    <AdminPageHeader
      title="实例总览"
      action={<Link href={paths.admin.issues()}><Button variant="outline" size="sm" className="gap-1.5 border-white/15 bg-white/5 text-white hover:bg-white/10 hover:text-white"><ClipboardList className="size-3.5" />查看全部 Issue<ArrowUpRight className="size-3.5" /></Button></Link>}
    />

    <section aria-label="实例运行概览" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
      {linkedStats.map(([label, value, Icon, href], index) => <Link key={label} href={href} className="group rounded-2xl focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
        <Card className={`h-full overflow-hidden ${glassPanelClass} transition-all duration-300 group-hover:-translate-y-0.5 group-hover:border-white/20 group-hover:bg-white/[0.075] ${index === 0 ? "border-l-4 border-l-success" : ""}`}>
          <CardContent className="relative min-h-[112px] p-4 sm:p-5">
            <div className="absolute right-4 top-4 flex size-8 items-center justify-center rounded-xl bg-success/10 text-success"><Icon className="size-4" /></div>
            <div className="text-caption text-white/45">{label}</div><div className="mt-2 font-heading text-display-sm font-semibold tracking-tight text-white">{isLoading ? "—" : compact.format(value)}</div>
          </CardContent>
        </Card>
      </Link>)}
    </section>

    <div className="mt-6"><InstanceResourceDeck cards={metricCards} /></div>

    <div className="mt-6 grid gap-6 xl:grid-cols-[minmax(0,1.65fr)_minmax(300px,0.85fr)]">
      <Card className={`overflow-hidden ${glassPanelClass}`}>
        <CardHeader className={`${glassHeaderClass} pb-4`}><div className="flex items-center justify-between gap-4"><CardTitle>任务执行趋势</CardTitle><span className="rounded-full bg-success/10 px-2.5 py-1 text-micro font-medium text-success">最近 30 天</span></div></CardHeader>
        <CardContent className="pt-5"><ChartContainer className="h-[330px] w-full aspect-auto cursor-pointer" config={{ task_count: { label: "创建", color: "var(--chart-1)" }, completed_count: { label: "完成", color: "var(--chart-2)" }, failed_count: { label: "失败", color: "var(--chart-5)" } }}><LineChart data={data?.trend ?? []} margin={{ left: 0, right: 12, top: 8 }} onClick={(state) => { if (state?.activeLabel) router.push(`${paths.admin.issues()}?task_date=${state.activeLabel}`); }}><CartesianGrid vertical={false} stroke="var(--border)" /><XAxis dataKey="day" tickLine={false} axisLine={false} tickFormatter={(v: string) => v.slice(5)} minTickGap={24} /><YAxis tickLine={false} axisLine={false} width={35} /><ChartTooltip content={<ChartTooltipContent />} /><Line type="monotone" dataKey="task_count" stroke="var(--color-task_count)" strokeWidth={2.5} activeDot={{ r: 5 }} dot={false} /><Line type="monotone" dataKey="completed_count" stroke="var(--color-completed_count)" strokeWidth={2.5} dot={false} /><Line type="monotone" dataKey="failed_count" stroke="var(--color-failed_count)" strokeWidth={2.5} dot={false} /></LineChart></ChartContainer></CardContent>
      </Card>

      <Card className={`overflow-hidden ${glassPanelClass}`}>
        <CardHeader className={`${glassHeaderClass} pb-4`}><CardTitle>当前运行状态</CardTitle></CardHeader>
        <CardContent className="space-y-1.5 pt-4">{statusRows.map(([label, value, href, Icon]) => <Link key={label} href={href} className="group flex items-center justify-between rounded-xl border border-transparent px-3 py-3 transition-colors hover:border-white/[0.08] hover:bg-white/[0.045]"><span className="flex items-center gap-2.5 text-body text-muted-foreground"><span className="flex size-8 items-center justify-center rounded-lg border border-white/[0.08] bg-white/[0.045] text-muted-foreground shadow-[inset_0_1px_0_rgba(255,255,255,.08)]"><Icon className="size-4" /></span>{label}</span><span className="flex items-center gap-1 font-heading text-title-lg font-semibold">{compact.format(value)}<ArrowUpRight className="size-3 text-faint-foreground transition-transform group-hover:translate-x-0.5" /></span></Link>)}</CardContent>
      </Card>
    </div>

    <section aria-label="工具使用概览" className="mt-6">
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {[
          ["工具调用量", tools?.summary.call_count ?? 0],
          ["涉及 Task", tools?.summary.task_count ?? 0],
          ["关联 Task 失败率", `${((tools?.summary.failed_task_rate ?? 0) * 100).toFixed(1)}%`],
          ["工具种类", tools?.summary.unique_tool_count ?? 0],
        ].map(([label, value]) => <Card key={label as string} className={glassPanelClass}><CardContent className="p-4"><div className="text-caption text-muted-foreground">{label}</div><div className="mt-2 font-heading text-display-sm font-semibold tracking-tight">{isLoading ? "—" : typeof value === "number" ? compact.format(value) : value}</div></CardContent></Card>)}
      </div>
      <div className="mt-3 grid gap-6 xl:grid-cols-[minmax(0,1.65fr)_minmax(300px,0.85fr)]">
        <Card className={`overflow-hidden ${glassPanelClass}`}>
          <CardHeader className={`${glassHeaderClass} pb-4`}><div className="flex flex-wrap items-center justify-between gap-3"><CardTitle>Workspace 排行榜</CardTitle><div className="flex rounded-lg border border-white/10 bg-black/20 p-1">{(["issues", "tokens"] as const).map((metric) => <button key={metric} type="button" onClick={() => setWorkspaceMetric(metric)} className={`rounded-md px-3 py-1.5 text-caption font-medium transition-colors ${workspaceMetric === metric ? "bg-[#18e879] text-[#04150c]" : "text-white/45 hover:text-white"}`}>{metric === "issues" ? "Issue 数量" : "Token 用量"}</button>)}</div></div></CardHeader>
          <CardContent className="pt-3">{workspacesLoading ? <div className="flex h-[360px] items-center justify-center text-body text-muted-foreground">正在加载…</div> : workspaceRanking.length === 0 ? <div className="flex h-[360px] items-center justify-center text-body text-muted-foreground">暂无 Workspace</div> : <div className="space-y-1">{workspaceRanking.map((workspace, index) => { const value = workspaceMetric === "issues" ? workspace.issue_count : workspace.token_count; return <Link key={workspace.id} href={paths.admin.workspace(workspace.id)} className="group grid grid-cols-[28px_minmax(120px,.7fr)_minmax(120px,1fr)_auto] items-center gap-3 rounded-lg px-2 py-2.5 transition-colors hover:bg-white/[0.045]"><span className="font-mono text-micro text-white/35">{String(index + 1).padStart(2, "0")}</span><span className="truncate text-body font-medium text-white/80">{workspace.name}</span><span className="h-1.5 overflow-hidden rounded-full bg-white/[0.07]"><span className="block h-full rounded-full bg-[#18e879] transition-[width] duration-300" style={{ width: `${Math.max(2, value / workspaceRankingMax * 100)}%` }} /></span><span className="min-w-16 text-right font-heading text-title-sm font-semibold text-white">{compact.format(value)}</span></Link>; })}</div>}</CardContent>
        </Card>
        <Card className={`overflow-hidden ${glassPanelClass}`}>
          <CardHeader className={`${glassHeaderClass} pb-4`}><CardTitle>常用工具</CardTitle></CardHeader>
          <CardContent className="pt-3">{(tools?.top_tools.length ?? 0) === 0 ? <div className="flex h-[240px] items-center justify-center text-body text-muted-foreground">暂无工具调用记录</div> : <div className="space-y-1">{tools?.top_tools.map((tool, index) => <div key={tool.tool} className="grid grid-cols-[24px_minmax(0,1fr)_auto] items-center gap-2 rounded-lg px-2 py-2.5 hover:bg-surface-hover"><span className="font-mono text-micro text-muted-foreground">{String(index + 1).padStart(2, "0")}</span><div className="min-w-0"><div className="truncate font-mono text-body font-medium">{tool.tool}</div><div className="text-micro text-muted-foreground">{tool.task_count} 个 Task · {tool.failed_task_count} 个最终失败</div></div><span className="font-heading text-title-sm font-semibold">{compact.format(tool.call_count)}</span></div>)}</div>}</CardContent>
        </Card>
      </div>
    </section>

    <Card className={`mt-6 overflow-hidden ${glassPanelClass}`}>
      <CardHeader className={`${glassHeaderClass} pb-4`}><CardTitle>Issue 创建与完成</CardTitle></CardHeader>
      <CardContent className="pt-5"><ChartContainer className="h-[260px] w-full aspect-auto cursor-pointer" config={{ created_count: { label: "创建", color: "var(--chart-1)" }, completed_count: { label: "完成", color: "var(--chart-2)" } }}><LineChart data={data?.issue_trend ?? []} onClick={() => router.push(paths.admin.issues())}><CartesianGrid vertical={false} stroke="var(--border)" /><XAxis dataKey="day" tickLine={false} axisLine={false} tickFormatter={(v: string) => v.slice(5)} /><YAxis tickLine={false} axisLine={false} width={35} /><ChartTooltip content={<ChartTooltipContent />} /><Line dataKey="created_count" stroke="var(--color-created_count)" strokeWidth={2.5} dot={false} /><Line dataKey="completed_count" stroke="var(--color-completed_count)" strokeWidth={2.5} dot={false} /></LineChart></ChartContainer></CardContent>
    </Card>
  </>;
}
