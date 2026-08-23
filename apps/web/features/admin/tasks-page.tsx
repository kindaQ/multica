"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { instanceTasksOptions, type InstanceAdminTaskFilters } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent } from "@multica/ui/components/ui/card";
import { Input } from "@multica/ui/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import { AdminPageHeader } from "./page-header";
import { AdminDate, AdminStatus } from "./resource-page";

const formatNumber=new Intl.NumberFormat("zh-CN",{notation:"compact",maximumFractionDigits:1});
const statuses=["","active","queued","dispatched","running","waiting_local_directory","completed","failed","cancelled"];

export function taskListHref(filters:InstanceAdminTaskFilters){const p=new URLSearchParams();Object.entries(filters).forEach(([k,v])=>{if(v!==undefined&&v!=="")p.set(k,String(v))});return `${paths.admin.tasks()}${p.size?`?${p}`:""}`}

export function AdminTasksPage(){
  const params=useSearchParams(); const router=useRouter();
  const filters:InstanceAdminTaskFilters={date:params.get("date")||undefined,date_from:params.get("date_from")||undefined,date_to:params.get("date_to")||undefined,workspace_id:params.get("workspace_id")||undefined,owner_user_id:params.get("owner_user_id")||undefined,initiator_user_id:params.get("initiator_user_id")||undefined,issue_id:params.get("issue_id")||undefined,include_child_issues:params.get("include_child_issues")==="true",agent_id:params.get("agent_id")||undefined,runtime_id:params.get("runtime_id")||undefined,provider:params.get("provider")||undefined,model:params.get("model")||undefined,status:params.get("status")||undefined,offset:Number(params.get("offset")||0),limit:100};
  const q=useQuery(instanceTasksOptions(filters));
  const set=(key:string,value:string)=>{const next=new URLSearchParams(params);if(value)next.set(key,value);else next.delete(key);if(key!=="offset")next.delete("offset");router.push(`${paths.admin.tasks()}?${next}`)};
  const offset=filters.offset??0;
  return <><AdminPageHeader title="Task" description={`统一执行明细 · ${q.data?.total??0} 条`} />
    <Card className="mb-5"><CardContent className="grid gap-3 pt-5 sm:grid-cols-2 xl:grid-cols-6">
      <Input type="date" value={filters.date??""} onChange={e=>set("date",e.target.value)} aria-label="精确创建日期" title="精确创建日期" />
      <Input type="date" value={filters.date_from??""} onChange={e=>set("date_from",e.target.value)} aria-label="开始日期" title="开始日期" />
      <Input type="date" value={filters.date_to??""} onChange={e=>set("date_to",e.target.value)} aria-label="结束日期" title="结束日期" />
      <Input placeholder="Workspace ID" value={filters.workspace_id??""} onChange={e=>set("workspace_id",e.target.value)} />
      <Input placeholder="Issue ID" value={filters.issue_id??""} onChange={e=>set("issue_id",e.target.value)} />
      <Input placeholder="Agent ID" value={filters.agent_id??""} onChange={e=>set("agent_id",e.target.value)} />
      <Input placeholder="Runtime ID" value={filters.runtime_id??""} onChange={e=>set("runtime_id",e.target.value)} />
      <Input placeholder="Owner 用户 ID" value={filters.owner_user_id??""} onChange={e=>set("owner_user_id",e.target.value)} />
      <Input placeholder="发起人用户 ID" value={filters.initiator_user_id??""} onChange={e=>set("initiator_user_id",e.target.value)} />
      <Input placeholder="Provider" value={filters.provider??""} onChange={e=>set("provider",e.target.value)} />
      <Input placeholder="Model" value={filters.model??""} onChange={e=>set("model",e.target.value)} />
      <select className="h-9 rounded-md border border-input bg-transparent px-3 text-body" value={filters.status??""} onChange={e=>set("status",e.target.value)}>{statuses.map(s=><option key={s} value={s}>{s||"全部状态"}</option>)}</select>
      {filters.issue_id&&<label className="flex h-9 items-center gap-2 rounded-md border border-input px-3 text-body"><input type="checkbox" checked={filters.include_child_issues===true} onChange={e=>set("include_child_issues",String(e.target.checked))}/>包含子 Issue</label>}
    </CardContent></Card>
    <Card><CardContent className="overflow-x-auto px-0"><Table><TableHeader><TableRow><TableHead className="px-4">Task / 状态</TableHead><TableHead>Issue / Workspace</TableHead><TableHead>Agent / Runtime</TableHead><TableHead>Owner / 发起人</TableHead><TableHead>模型</TableHead><TableHead>Token</TableHead><TableHead>时间</TableHead></TableRow></TableHeader><TableBody>
      {q.isLoading?<TableRow><TableCell colSpan={7} className="h-28 text-center">正在加载…</TableCell></TableRow>:(q.data?.tasks??[]).map(t=><TableRow key={t.id} className="align-top"><TableCell className="px-4"><Link className="font-mono text-caption font-medium hover:underline" href={paths.admin.task(t.id)}>{t.id.slice(0,8)}</Link><div className="mt-1"><AdminStatus value={t.status}/></div>{t.error&&<div className="mt-1 max-w-52 truncate text-caption text-destructive">{t.error}</div>}</TableCell><TableCell><Link className="font-medium hover:underline" href={paths.admin.issue(t.issue_id)}>{t.issue_key}</Link><div className="max-w-64 truncate text-caption text-muted-foreground">{t.issue_title}</div><Link className="text-caption text-muted-foreground hover:text-foreground" href={paths.admin.workspace(t.workspace_id)}>{t.workspace_name}</Link></TableCell><TableCell><Link className="font-medium hover:underline" href={paths.admin.agent(t.agent_id)}>{t.agent_name}</Link><div><Link className="text-caption text-muted-foreground hover:text-foreground" href={paths.admin.runtime(t.runtime_id)}>{t.runtime_name}</Link></div></TableCell><TableCell>{t.owner_user_id?<Link href={paths.admin.user(t.owner_user_id)} className="hover:underline">{t.owner_name||"未命名"}</Link>:"—"}<div className="text-caption text-muted-foreground">发起：{t.initiator_user_id?<Link href={paths.admin.user(t.initiator_user_id)} className="hover:underline">{t.initiator_name||"未命名"}</Link>:"—"}</div></TableCell><TableCell><div>{t.providers||"—"}</div><div className="max-w-48 truncate text-caption text-muted-foreground">{t.models||"—"}</div></TableCell><TableCell className="font-mono">{formatNumber.format(t.token_count)}</TableCell><TableCell><AdminDate value={t.created_at}/><div className="text-caption text-muted-foreground">{t.duration_ms?`${Math.round(t.duration_ms/1000)}s`:"—"}</div></TableCell></TableRow>)}
    </TableBody></Table><div className="flex items-center justify-end gap-3 border-t px-4 py-4"><Button variant="outline" size="sm" disabled={offset===0} onClick={()=>set("offset",String(Math.max(0,offset-100)))}>上一页</Button><span className="text-caption text-muted-foreground">{offset+1}–{Math.min(offset+100,q.data?.total??0)} / {q.data?.total??0}</span><Button variant="outline" size="sm" disabled={offset+100>=(q.data?.total??0)} onClick={()=>set("offset",String(offset+100))}>下一页</Button></div></CardContent></Card></>;
}
