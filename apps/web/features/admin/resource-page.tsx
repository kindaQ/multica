"use client";

import type { ReactNode } from "react";
import { useState } from "react";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent } from "@multica/ui/components/ui/card";
import { Input } from "@multica/ui/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import { Search } from "lucide-react";
import { AdminPageHeader } from "./page-header";

export interface AdminColumn<T> { key: string; label: string; render: (row: T) => ReactNode; }

export function AdminResourcePage<T extends { id: string }>({ title, description, rows, columns, loading, search, onSearch, page, onPage }: {
  title: string; description: string; rows: T[]; columns: AdminColumn<T>[]; loading: boolean; search: string; onSearch: (value: string) => void; page?: number; onPage?: (page: number) => void;
}) {
  const [draft, setDraft] = useState(search);
  return <>
    <AdminPageHeader title={title} description={description} action={<form className="flex w-80 gap-2" onSubmit={(e) => { e.preventDefault(); onSearch(draft); }}><div className="relative flex-1"><Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" /><Input value={draft} onChange={(e) => setDraft(e.target.value)} placeholder="搜索" className="pl-9" /></div><Button type="submit" variant="outline">查询</Button></form>} />
    <Card><CardContent className="px-0"><Table><TableHeader><TableRow>{columns.map((column) => <TableHead key={column.key} className="px-4">{column.label}</TableHead>)}</TableRow></TableHeader><TableBody>{loading ? <TableRow><TableCell colSpan={columns.length} className="h-28 text-center text-muted-foreground">正在加载…</TableCell></TableRow> : rows.length === 0 ? <TableRow><TableCell colSpan={columns.length} className="h-28 text-center text-muted-foreground">暂无数据</TableCell></TableRow> : rows.map((row) => <TableRow key={row.id}>{columns.map((column) => <TableCell key={column.key} className="px-4">{column.render(row)}</TableCell>)}</TableRow>)}</TableBody></Table>{onPage && <div className="flex items-center justify-end gap-2 border-t border-border px-4 pt-4"><Button variant="outline" size="sm" disabled={(page ?? 0) === 0 || loading} onClick={() => onPage(Math.max(0, (page ?? 0) - 1))}>上一页</Button><span className="min-w-14 text-center text-caption text-muted-foreground">第 {(page ?? 0) + 1} 页</span><Button variant="outline" size="sm" disabled={rows.length < 100 || loading} onClick={() => onPage((page ?? 0) + 1)}>下一页</Button></div>}</CardContent></Card>
  </>;
}

export function AdminStatus({ value }: { value: string }) {
  const active = ["active", "online", "working", "running", "in_progress", "completed", "done"].includes(value);
  return <span className="inline-flex items-center gap-1.5 text-body"><span className={`size-1.5 rounded-full ${active ? "bg-emerald-500" : "bg-muted-foreground/60"}`} />{value}</span>;
}

export function AdminDate({ value }: { value: string | null }) {
  return <span className="text-muted-foreground">{value ? new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)) : "—"}</span>;
}
