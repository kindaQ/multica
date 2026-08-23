"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { instanceDimensionOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@multica/ui/components/ui/chart";
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";
import { AdminPageHeader } from "./page-header";

type Resource="users"|"workspaces"|"issues"|"agents"|"runtimes";
const nf=new Intl.NumberFormat("zh-CN",{notation:"compact",maximumFractionDigits:1});
function issueListHref(resource:Resource,id:string,date?:string){const p=new URLSearchParams();if(resource==="users")p.set("owner_user_id",id);if(resource==="workspaces")p.set("workspace_id",id);if(resource==="agents")p.set("agent_id",id);if(resource==="runtimes")p.set("runtime_id",id);if(resource==="issues")return paths.admin.issue(id);if(date)p.set("task_date",date);return `${paths.admin.issues()}${p.size?`?${p}`:""}`}

export function AdminDimensionDetailPage({resource,id}:{resource:Resource;id:string}){
  const [children,setChildren]=useState(true);const router=useRouter();
  const q=useQuery(instanceDimensionOptions(resource,id,{include_child_issues:children}));const data=q.data;
  return <><AdminPageHeader title={data?.entity.name||"详情"} description={data?.entity.subtitle||"正在加载…"} action={<div className="flex gap-2">{resource==="issues"&&<Button size="sm" variant={children?"default":"outline"} onClick={()=>setChildren(v=>!v)}>{children?"包含子 Issue":"仅当前 Issue"}</Button>}<Button size="sm" variant="outline" onClick={()=>router.push(issueListHref(resource,id))}>查看 Issue</Button></div>}/>
    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">{[["Task",data?.summary.task_count??0],["已完成",data?.summary.completed_task_count??0],["失败",data?.summary.failed_task_count??0],["Token",data?.summary.token_count??0]].map(([label,value])=><Card key={label as string}><CardContent><div className="text-caption text-muted-foreground">{label}</div><div className="mt-2 font-heading text-display-sm font-semibold">{q.isLoading?"—":nf.format(value as number)}</div></CardContent></Card>)}</div>
    <div className="mt-6 grid gap-6 xl:grid-cols-2"><Card><CardHeader><CardTitle>Task 曲线</CardTitle><CardDescription>点击日期查看对应 Issue</CardDescription></CardHeader><CardContent><ChartContainer className="h-[300px] w-full aspect-auto cursor-pointer" config={{task_count:{label:"Task",color:"var(--chart-1)"},completed_count:{label:"完成",color:"var(--chart-2)"},failed_count:{label:"失败",color:"var(--chart-5)"}}}><LineChart data={data?.trend??[]} onClick={s=>{if(s?.activeLabel)router.push(issueListHref(resource,id,String(s.activeLabel)))}}><CartesianGrid vertical={false}/><XAxis dataKey="day" tickFormatter={(v:string)=>v.slice(5)} tickLine={false} axisLine={false}/><YAxis width={35} tickLine={false} axisLine={false}/><ChartTooltip content={<ChartTooltipContent/>}/><Line dataKey="task_count" stroke="var(--color-task_count)" strokeWidth={2} dot={false}/><Line dataKey="completed_count" stroke="var(--color-completed_count)" strokeWidth={2} dot={false}/><Line dataKey="failed_count" stroke="var(--color-failed_count)" strokeWidth={2} dot={false}/></LineChart></ChartContainer></CardContent></Card><Card><CardHeader><CardTitle>Token 曲线</CardTitle><CardDescription>按 Agent Owner 归集</CardDescription></CardHeader><CardContent><ChartContainer className="h-[300px] w-full aspect-auto cursor-pointer" config={{token_count:{label:"Token",color:"var(--chart-3)"}}}><LineChart data={data?.trend??[]} onClick={s=>{if(s?.activeLabel)router.push(issueListHref(resource,id,String(s.activeLabel)))}}><CartesianGrid vertical={false}/><XAxis dataKey="day" tickFormatter={(v:string)=>v.slice(5)} tickLine={false} axisLine={false}/><YAxis width={42} tickFormatter={(v:number)=>nf.format(v)} tickLine={false} axisLine={false}/><ChartTooltip content={<ChartTooltipContent/>}/><Line dataKey="token_count" stroke="var(--color-token_count)" strokeWidth={2} dot={false}/></LineChart></ChartContainer></CardContent></Card></div>
    <Card className="mt-6"><CardHeader><CardTitle>Token 构成</CardTitle></CardHeader><CardContent className="grid gap-5 sm:grid-cols-4">{[["输入",data?.summary.input_tokens??0],["输出",data?.summary.output_tokens??0],["缓存读取",data?.summary.cache_read_tokens??0],["缓存写入",data?.summary.cache_write_tokens??0]].map(([l,v])=><div key={l as string}><div className="text-caption text-muted-foreground">{l}</div><div className="mt-1 font-mono text-title-lg">{nf.format(v as number)}</div></div>)}</CardContent></Card>
  </>;
}
