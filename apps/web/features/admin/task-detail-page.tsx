"use client";
import type { ReactNode } from "react";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { instanceTaskOptions } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Card,CardContent,CardHeader,CardTitle } from "@multica/ui/components/ui/card";
import { AdminPageHeader } from "./page-header";
import { AdminDate,AdminStatus } from "./resource-page";
export function AdminTaskDetailPage({id}:{id:string}){
  const q=useQuery(instanceTaskOptions(id));const t=q.data;
  if(!t)return <AdminPageHeader title="Task" description={q.isLoading?"正在加载…":"Task 不存在"}/>;
  const rows:Array<[string,ReactNode]>=[["状态",<AdminStatus key="s" value={t.status}/>],["Issue",<Link key="i" href={paths.admin.issue(t.issue_id)} className="hover:underline">{t.issue_key} {t.issue_title}</Link>],["Workspace",<Link key="w" href={paths.admin.workspace(t.workspace_id)} className="hover:underline">{t.workspace_name}</Link>],["Agent",<Link key="a" href={paths.admin.agent(t.agent_id)} className="hover:underline">{t.agent_name}</Link>],["Runtime",<Link key="r" href={paths.admin.runtime(t.runtime_id)} className="hover:underline">{t.runtime_name}</Link>],["Owner",t.owner_user_id?<Link key="o" href={paths.admin.user(t.owner_user_id)}>{t.owner_name}</Link>:"—"],["发起人",t.initiator_user_id?<Link key="u" href={paths.admin.user(t.initiator_user_id)}>{t.initiator_name}</Link>:"—"],["Provider / Model",`${t.providers||"—"} / ${t.models||"—"}`],["创建",<AdminDate key="c" value={t.created_at}/>],["开始",<AdminDate key="b" value={t.started_at}/>],["完成",<AdminDate key="e" value={t.completed_at}/>],["耗时",`${Math.round(t.duration_ms/1000)} 秒`],["Token",`${t.token_count.toLocaleString()}（输入 ${t.input_tokens.toLocaleString()} / 输出 ${t.output_tokens.toLocaleString()} / 缓存读 ${t.cache_read_tokens.toLocaleString()} / 写 ${t.cache_write_tokens.toLocaleString()}）`],["错误",t.error||"—"]];
  return <><AdminPageHeader title={`Task ${t.id.slice(0,8)}`} description={t.id}/><Card><CardHeader><CardTitle>执行明细</CardTitle></CardHeader><CardContent className="grid gap-x-8 gap-y-5 md:grid-cols-2">{rows.map(([label,value])=><div key={label}><div className="text-caption text-muted-foreground">{label}</div><div className="mt-1 break-words text-body">{value}</div></div>)}</CardContent></Card></>;
}
