"use client";

import type { ReactNode } from "react";
import { useState } from "react";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent } from "@multica/ui/components/ui/card";
import { Input } from "@multica/ui/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@multica/ui/components/ui/table";
import { ChevronLeft, ChevronRight, Database, Search, SlidersHorizontal } from "lucide-react";
import { AdminPageHeader } from "./page-header";

export interface AdminColumn<T> { key: string; label: string; render: (row: T) => ReactNode; }

export function AdminResourcePage<T extends { id: string }>({ title, description, rows, columns, loading, search, onSearch, page, onPage }: {
  title: string; description: string; rows: T[]; columns: AdminColumn<T>[]; loading: boolean; search: string; onSearch: (value: string) => void; page?: number; onPage?: (page: number) => void;
}) {
  const [draft, setDraft] = useState(search);
  return <>
    <AdminPageHeader title={title} description={description} action={<form className="flex w-full min-w-0 gap-2 sm:w-80" onSubmit={(e) => { e.preventDefault(); onSearch(draft); }}><div className="relative min-w-0 flex-1"><Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" /><Input value={draft} onChange={(e) => setDraft(e.target.value)} placeholder="搜索资源" className="h-9 border-border/80 bg-background pl-9" /></div><Button type="submit" variant="outline" size="sm" className="h-9 shrink-0">查询</Button></form>} />
    <Card className="overflow-hidden border-border/80 shadow-sm">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/70 bg-muted/25 px-4 py-3 sm:px-5">
        <div className="flex items-center gap-2 text-caption text-muted-foreground"><Database className="size-3.5 text-brand" />资源列表<span className="text-faint-foreground">·</span>{loading ? "正在同步" : `当前页 ${rows.length} 条`}</div>
        <div className="flex items-center gap-1.5 text-micro text-muted-foreground"><SlidersHorizontal className="size-3.5" />支持搜索与分页</div>
      </div>
      <CardContent className="overflow-x-auto px-0">
        <Table>
          <TableHeader><TableRow className="hover:bg-transparent">{columns.map((column) => <TableHead key={column.key} className="whitespace-nowrap px-4 text-micro font-semibold uppercase tracking-[0.08em] text-muted-foreground">{column.label}</TableHead>)}</TableRow></TableHeader>
          <TableBody>{loading ? <TableRow><TableCell colSpan={columns.length} className="h-32 text-center text-muted-foreground">正在加载…</TableCell></TableRow> : rows.length === 0 ? <TableRow><TableCell colSpan={columns.length} className="h-32 text-center text-muted-foreground">暂无数据</TableCell></TableRow> : rows.map((row) => <TableRow key={row.id} className="group border-border/60 hover:bg-surface-hover">{columns.map((column) => <TableCell key={column.key} className="px-4 py-3.5">{column.render(row)}</TableCell>)}</TableRow>)}</TableBody>
        </Table>
      </CardContent>
      {onPage && <div className="flex items-center justify-between gap-3 border-t border-border/70 px-4 py-3 sm:px-5"><span className="text-caption text-muted-foreground">第 {(page ?? 0) + 1} 页</span><div className="flex items-center gap-2"><Button variant="outline" size="sm" className="h-8" disabled={(page ?? 0) === 0 || loading} onClick={() => onPage(Math.max(0, (page ?? 0) - 1))}><ChevronLeft className="size-3.5" />上一页</Button><Button variant="outline" size="sm" className="h-8" disabled={rows.length < 100 || loading} onClick={() => onPage((page ?? 0) + 1)}>下一页<ChevronRight className="size-3.5" /></Button></div></div>}
    </Card>
  </>;
}

export function AdminStatus({ value }: { value: string }) {
  const labels: Record<string, string> = { active: "活跃", online: "在线", working: "工作中", running: "运行中", in_progress: "进行中", completed: "已完成", done: "已完成", failed: "失败", offline: "离线", inactive: "未激活", error: "异常" };
  const positive = ["active", "online", "working", "running", "in_progress", "completed", "done"].includes(value);
  const negative = ["failed", "error"].includes(value);
  return <span className="inline-flex items-center gap-1.5 text-body"><span className={`size-1.5 rounded-full ${negative ? "bg-destructive" : positive ? "bg-success" : "bg-muted-foreground/60"}`} />{labels[value] ?? value}</span>;
}

export function AdminDate({ value }: { value: string | null }) {
  return <span className="text-muted-foreground">{value ? new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)) : "—"}</span>;
}
