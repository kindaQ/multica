"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@multica/core/api";
import { instanceAdminKeys, instanceAdminsOptions } from "@multica/core/admin";
import { Badge } from "@multica/ui/components/ui/badge";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { Input } from "@multica/ui/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import { toast } from "sonner";
import { AdminPageHeader } from "./page-header";
import { AdminDate } from "./resource-page";

export function AdminsPage() {
  const qc = useQueryClient();
  const { data = [], isLoading } = useQuery(instanceAdminsOptions());
  const [email, setEmail] = useState("");
  const refresh = () => qc.invalidateQueries({ queryKey: instanceAdminKeys.all });
  const add = useMutation({ mutationFn: () => api.grantInstanceAdmin(email), onSuccess: (admin) => { setEmail(""); refresh(); toast.success(admin.status === "active" ? "管理员已添加" : "管理员邀请已保存，将在该邮箱首次登录时激活"); }, onError: (e) => toast.error(e instanceof Error ? e.message : "添加失败") });
  const submitAdd = () => { if (email.trim() && !add.isPending) add.mutate(); };
  const remove = useMutation({ mutationFn: (target: string) => api.revokeInstanceAdmin(target), onSuccess: () => { refresh(); toast.success("管理员已移除"); }, onError: (e) => toast.error(e instanceof Error ? e.message : "移除失败") });
  return <>
    <AdminPageHeader title="管理员账号" description="管理员使用普通登录入口，但可以查看整个实例；该权限不依赖 Workspace。" />
    <Card className="mb-6"><CardHeader><CardTitle>添加管理员</CardTitle><CardDescription>输入已注册或尚未注册的邮箱。尚未注册的邮箱会在首次成功登录时自动激活。</CardDescription></CardHeader><CardContent><form className="flex max-w-xl gap-2" onSubmit={(e) => { e.preventDefault(); submitAdd(); }}><Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="name@example.com" /><Button type="submit" onClick={(e) => { e.preventDefault(); submitAdd(); }} disabled={!email.trim() || add.isPending}>{add.isPending ? "添加中…" : "添加管理员"}</Button></form></CardContent></Card>
    <Card><CardContent className="px-0"><Table><TableHeader><TableRow><TableHead className="px-4">账号</TableHead><TableHead>状态</TableHead><TableHead>添加时间</TableHead><TableHead>激活时间</TableHead><TableHead className="px-4 text-right">操作</TableHead></TableRow></TableHeader><TableBody>{isLoading ? <TableRow><TableCell colSpan={5} className="h-28 text-center text-muted-foreground">正在加载…</TableCell></TableRow> : data.map((admin) => <TableRow key={admin.email}><TableCell className="px-4"><div className="font-medium">{admin.user_name || admin.email}</div>{admin.user_name && <div className="text-caption text-muted-foreground">{admin.email}</div>}</TableCell><TableCell><Badge variant={admin.status === "active" ? "secondary" : "outline"}>{admin.status === "active" ? "已激活" : "待首次登录"}</Badge></TableCell><TableCell><AdminDate value={admin.created_at} /></TableCell><TableCell><AdminDate value={admin.activated_at} /></TableCell><TableCell className="px-4 text-right"><Button size="sm" variant="ghost" disabled={remove.isPending} onClick={() => { if (window.confirm(`确认移除管理员 ${admin.email}？`)) remove.mutate(admin.email); }}>移除</Button></TableCell></TableRow>)}</TableBody></Table></CardContent></Card>
  </>;
}
