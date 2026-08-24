"use client";

import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { instanceOverviewOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@multica/ui/components/ui/chart";
import { Activity, AlertTriangle, ArrowUpRight, Bot, Boxes, CheckCircle2, ClipboardList, Coins, Gauge, ListChecks, Users, Workflow, Wrench, type LucideIcon } from "lucide-react";
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import { InstanceResourceDeck, type InstanceMetricCard } from "./instance-resource-deck";
import { AdminPageHeader } from "./page-header";

const compact = new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 });
const glassPanelClass = "relative border-white/[0.12] bg-[linear-gradient(145deg,rgba(255,255,255,.075),rgba(255,255,255,.018))] shadow-[inset_0_1px_0_rgba(255,255,255,.11),inset_0_-1px_0_rgba(255,255,255,.025),0_20px_55px_rgba(0,0,0,.26)] backdrop-blur-xl before:pointer-events-none before:absolute before:-left-14 before:-top-24 before:h-[220%] before:w-16 before:rotate-[24deg] before:bg-gradient-to-r before:from-transparent before:via-white/[0.045] before:to-transparent";
const glassHeaderClass = "border-b border-white/[0.08] bg-[linear-gradient(100deg,rgba(255,255,255,.055),rgba(255,255,255,.012)_58%,transparent)]";

export function AdminOverviewPage() {
  const router = useRouter();
  const { data, isLoading } = useQuery(instanceOverviewOptions());
  const c = data?.counts;
  const tools = data?.tool_analytics;
  const linkedStats: Array<[string, number, LucideIcon, string, string]> = [
    ["正在执行", c?.running_task_count ?? 0, Activity, `${paths.admin.issues()}?task_status=running`, "当前 Task"],
    ["已完成 Task", c?.completed_task_count ?? 0, CheckCircle2, `${paths.admin.issues()}?task_status=completed`, "累计完成"],
    ["失败 Task", c?.failed_task_count ?? 0, AlertTriangle, `${paths.admin.issues()}?task_status=failed`, "需要关注"],
    ["工具调用", tools?.summary.call_count ?? 0, Wrench, paths.admin.issues(), "执行记录"],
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
    { id: "users", kind: "ACCOUNT", title: "账号数量", subtitle: "实例内全部账号", value: compact.format(c?.user_count ?? 0), status: "账号总量", meta: `${compact.format(c?.workspace_count ?? 0)} 个 Workspace`, href: paths.admin.users(), icon: Users, accent: "bg-rose-400" },
    { id: "workspaces", kind: "WORKSPACE", title: "Workspace 数量", subtitle: "团队工作空间", value: compact.format(c?.workspace_count ?? 0), status: "团队空间", meta: `${compact.format(c?.user_count ?? 0)} 个账号`, href: paths.admin.workspaces(), icon: Boxes, accent: "bg-cyan-400" },
    { id: "issues", kind: "ISSUE", title: "Issue 数量", subtitle: "全实例议题", value: compact.format(c?.issue_count ?? 0), status: `${compact.format(c?.running_issue_count ?? 0)} 个运行中`, meta: `${compact.format(c?.task_count ?? 0)} 个 Task`, href: paths.admin.issues(), icon: ClipboardList, accent: "bg-violet-400" },
    { id: "agents", kind: "AGENT", title: "Agent 数量", subtitle: "可执行智能体", value: compact.format(c?.agent_count ?? 0), status: `${compact.format(c?.running_agent_count ?? 0)} 个运行中`, meta: `${compact.format(c?.runtime_count ?? 0)} 个 Runtime`, href: paths.admin.agents(), icon: Bot, accent: "bg-amber-400" },
    { id: "runtimes", kind: "RUNTIME", title: "Runtime 数量", subtitle: "实例运行环境", value: compact.format(c?.runtime_count ?? 0), status: "运行环境", meta: `${compact.format(c?.agent_count ?? 0)} 个 Agent`, href: paths.admin.runtimes(), icon: Workflow, accent: "bg-sky-400" },
    { id: "tasks", kind: "TASK", title: "Task 数量", subtitle: "全部执行记录", value: compact.format(c?.task_count ?? 0), status: `${compact.format(c?.running_task_count ?? 0)} 个运行中`, meta: `${compact.format(c?.completed_task_count ?? 0)} 个已完成`, href: paths.admin.issues(), icon: Activity, accent: "bg-orange-400" },
    { id: "tokens", kind: "TOKEN", title: "Token 用量", subtitle: "实例累计消耗", value: compact.format(c?.token_count ?? 0), status: "累计消耗", meta: `${compact.format(tools?.summary.call_count ?? 0)} 次工具调用`, href: paths.admin.issues(), icon: Coins, accent: "bg-emerald-400" },
  ];

  return <>
    <AdminPageHeader
      title="实例总览"
      description="查看整个 Multica 实例的规模、执行情况和最近 30 天趋势。"
      action={<Link href={paths.admin.issues()}><Button variant="outline" size="sm" className="gap-1.5 border-white/15 bg-white/5 text-white hover:bg-white/10 hover:text-white"><ClipboardList className="size-3.5" />查看全部 Issue<ArrowUpRight className="size-3.5" /></Button></Link>}
    />

    <section aria-label="实例运行概览" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
      {linkedStats.map(([label, value, Icon, href, caption], index) => <Link key={label} href={href} className="group rounded-2xl focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
        <Card className={`h-full overflow-hidden ${glassPanelClass} transition-all duration-300 group-hover:-translate-y-0.5 group-hover:border-white/20 group-hover:bg-white/[0.075] ${index === 0 ? "border-l-4 border-l-success" : ""}`}>
          <CardContent className="relative flex min-h-[132px] flex-col justify-between p-4 sm:p-5">
            <div className="absolute right-4 top-4 flex size-8 items-center justify-center rounded-xl bg-success/10 text-success"><Icon className="size-4" /></div>
            <div><div className="text-caption text-white/45">{label}</div><div className="mt-2 font-heading text-display-sm font-semibold tracking-tight text-white">{isLoading ? "—" : compact.format(value)}</div></div>
            <div className="flex items-center gap-1.5 text-micro text-white/40"><span>{caption}</span><ArrowUpRight className="size-3 transition-transform group-hover:translate-x-0.5" /></div>
          </CardContent>
        </Card>
      </Link>)}
    </section>

    <div className="mt-6"><InstanceResourceDeck cards={metricCards} /></div>

    <div className="mt-6 grid gap-6 xl:grid-cols-[minmax(0,1.65fr)_minmax(300px,0.85fr)]">
      <Card className={`overflow-hidden ${glassPanelClass}`}>
        <CardHeader className={`${glassHeaderClass} pb-4`}><div className="flex items-start justify-between gap-4"><div><div className="mb-1 flex items-center gap-2 text-micro font-semibold uppercase tracking-[0.12em] text-brand"><Gauge className="size-3.5" />运行脉冲</div><CardTitle>任务执行趋势</CardTitle><CardDescription className="mt-1">点击任意日期查看当天有执行记录的 Issue</CardDescription></div><span className="rounded-full bg-success/10 px-2.5 py-1 text-micro font-medium text-success">最近 30 天</span></div></CardHeader>
        <CardContent className="pt-5"><ChartContainer className="h-[330px] w-full aspect-auto cursor-pointer" config={{ task_count: { label: "创建", color: "var(--chart-1)" }, completed_count: { label: "完成", color: "var(--chart-2)" }, failed_count: { label: "失败", color: "var(--chart-5)" } }}><LineChart data={data?.trend ?? []} margin={{ left: 0, right: 12, top: 8 }} onClick={(state) => { if (state?.activeLabel) router.push(`${paths.admin.issues()}?task_date=${state.activeLabel}`); }}><CartesianGrid vertical={false} stroke="var(--border)" /><XAxis dataKey="day" tickLine={false} axisLine={false} tickFormatter={(v: string) => v.slice(5)} minTickGap={24} /><YAxis tickLine={false} axisLine={false} width={35} /><ChartTooltip content={<ChartTooltipContent />} /><Line type="monotone" dataKey="task_count" stroke="var(--color-task_count)" strokeWidth={2.5} activeDot={{ r: 5 }} dot={false} /><Line type="monotone" dataKey="completed_count" stroke="var(--color-completed_count)" strokeWidth={2.5} dot={false} /><Line type="monotone" dataKey="failed_count" stroke="var(--color-failed_count)" strokeWidth={2.5} dot={false} /></LineChart></ChartContainer></CardContent>
      </Card>

      <Card className={`overflow-hidden ${glassPanelClass}`}>
        <CardHeader className={`${glassHeaderClass} pb-4`}><div className="mb-1 flex items-center gap-2 text-micro font-semibold uppercase tracking-[0.12em] text-brand"><Activity className="size-3.5" />实时摘要</div><CardTitle>当前运行状态</CardTitle><CardDescription className="mt-1">运行中只统计 status=running 的 Task；点击 Agent 或 Issue 可继续下钻</CardDescription></CardHeader>
        <CardContent className="space-y-1.5 pt-4">{statusRows.map(([label, value, href, Icon]) => <Link key={label} href={href} className="group flex items-center justify-between rounded-xl border border-transparent px-3 py-3 transition-colors hover:border-white/[0.08] hover:bg-white/[0.045]"><span className="flex items-center gap-2.5 text-body text-muted-foreground"><span className="flex size-8 items-center justify-center rounded-lg border border-white/[0.08] bg-white/[0.045] text-muted-foreground shadow-[inset_0_1px_0_rgba(255,255,255,.08)]"><Icon className="size-4" /></span>{label}</span><span className="flex items-center gap-1 font-heading text-title-lg font-semibold">{compact.format(value)}<ArrowUpRight className="size-3 text-faint-foreground transition-transform group-hover:translate-x-0.5" /></span></Link>)}</CardContent>
      </Card>
    </div>

    <section aria-labelledby="tool-analytics-title" className="mt-6">
      <div className="mb-3 flex items-end justify-between gap-4">
        <div><div className="mb-1 flex items-center gap-2 text-micro font-semibold uppercase tracking-[0.12em] text-brand"><Wrench className="size-3.5" />执行工具</div><h2 id="tool-analytics-title" className="font-heading text-title-lg font-semibold">工具使用概览</h2></div>
        <div className="text-caption text-muted-foreground">失败率按“使用过工具且最终失败的 Task”统计</div>
      </div>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {[
          ["工具调用量", tools?.summary.call_count ?? 0, "已记录的 tool_use"],
          ["涉及 Task", tools?.summary.task_count ?? 0, "至少调用过一次工具"],
          ["关联 Task 失败率", `${((tools?.summary.failed_task_rate ?? 0) * 100).toFixed(1)}%`, `${tools?.summary.failed_task_count ?? 0} 个 Task 最终失败`],
          ["工具种类", tools?.summary.unique_tool_count ?? 0, `${tools?.summary.result_count ?? 0} 条执行结果`],
        ].map(([label, value, caption]) => <Card key={label as string} className={glassPanelClass}><CardContent className="p-4"><div className="text-caption text-muted-foreground">{label}</div><div className="mt-2 font-heading text-display-sm font-semibold tracking-tight">{isLoading ? "—" : typeof value === "number" ? compact.format(value) : value}</div><div className="mt-2 text-micro text-muted-foreground">{caption}</div></CardContent></Card>)}
      </div>
      <div className="mt-3 grid gap-6 xl:grid-cols-[minmax(0,1.65fr)_minmax(300px,0.85fr)]">
        <Card className={`overflow-hidden ${glassPanelClass}`}>
          <CardHeader className={`${glassHeaderClass} pb-4`}><div className="flex items-center justify-between gap-4"><div><CardTitle>工具调用趋势</CardTitle><CardDescription className="mt-1">最近 30 天；点击日期查看对应 Issue</CardDescription></div><Wrench className="size-5 text-brand" /></div></CardHeader>
          <CardContent className="pt-5"><ChartContainer className="h-[280px] w-full aspect-auto cursor-pointer" config={{ call_count: { label: "工具调用", color: "var(--chart-1)" }, failed_task_call_count: { label: "失败 Task 内调用", color: "var(--chart-5)" } }}><LineChart data={tools?.trend ?? []} margin={{ left: 0, right: 12, top: 8 }} onClick={(state) => { if (state?.activeLabel) router.push(`${paths.admin.issues()}?task_date=${state.activeLabel}`); }}><CartesianGrid vertical={false} stroke="var(--border)" /><XAxis dataKey="day" tickLine={false} axisLine={false} tickFormatter={(v: string) => v.slice(5)} minTickGap={24} /><YAxis tickLine={false} axisLine={false} width={35} /><ChartTooltip content={<ChartTooltipContent />} /><Line type="monotone" dataKey="call_count" stroke="var(--color-call_count)" strokeWidth={2.5} dot={false} /><Line type="monotone" dataKey="failed_task_call_count" stroke="var(--color-failed_task_call_count)" strokeWidth={2.5} dot={false} /></LineChart></ChartContainer></CardContent>
        </Card>
        <Card className={`overflow-hidden ${glassPanelClass}`}>
          <CardHeader className={`${glassHeaderClass} pb-4`}><div className="mb-1 flex items-center gap-2 text-micro font-semibold uppercase tracking-[0.12em] text-brand"><ListChecks className="size-3.5" />Top 10</div><CardTitle>常用工具</CardTitle><CardDescription className="mt-1">按调用次数排序</CardDescription></CardHeader>
          <CardContent className="pt-3">{(tools?.top_tools.length ?? 0) === 0 ? <div className="flex h-[240px] items-center justify-center text-body text-muted-foreground">暂无工具调用记录</div> : <div className="space-y-1">{tools?.top_tools.map((tool, index) => <div key={tool.tool} className="grid grid-cols-[24px_minmax(0,1fr)_auto] items-center gap-2 rounded-lg px-2 py-2.5 hover:bg-surface-hover"><span className="font-mono text-micro text-muted-foreground">{String(index + 1).padStart(2, "0")}</span><div className="min-w-0"><div className="truncate font-mono text-body font-medium">{tool.tool}</div><div className="text-micro text-muted-foreground">{tool.task_count} 个 Task · {tool.failed_task_count} 个最终失败</div></div><span className="font-heading text-title-sm font-semibold">{compact.format(tool.call_count)}</span></div>)}</div>}</CardContent>
        </Card>
      </div>
    </section>

    <Card className={`mt-6 overflow-hidden ${glassPanelClass}`}>
      <CardHeader className={`${glassHeaderClass} pb-4`}><div className="flex items-center justify-between gap-4"><div><CardTitle>Issue 创建与完成</CardTitle><CardDescription className="mt-1">完成时间来自首次进入 done 的状态记录；点击日期查看 Issue</CardDescription></div><ClipboardList className="size-5 text-brand" /></div></CardHeader>
      <CardContent className="pt-5"><ChartContainer className="h-[260px] w-full aspect-auto cursor-pointer" config={{ created_count: { label: "创建", color: "var(--chart-1)" }, completed_count: { label: "完成", color: "var(--chart-2)" } }}><LineChart data={data?.issue_trend ?? []} onClick={() => router.push(paths.admin.issues())}><CartesianGrid vertical={false} stroke="var(--border)" /><XAxis dataKey="day" tickLine={false} axisLine={false} tickFormatter={(v: string) => v.slice(5)} /><YAxis tickLine={false} axisLine={false} width={35} /><ChartTooltip content={<ChartTooltipContent />} /><Line dataKey="created_count" stroke="var(--color-created_count)" strokeWidth={2.5} dot={false} /><Line dataKey="completed_count" stroke="var(--color-completed_count)" strokeWidth={2.5} dot={false} /></LineChart></ChartContainer></CardContent>
    </Card>
  </>;
}
