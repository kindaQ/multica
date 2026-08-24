"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { useAuthStore } from "@multica/core/auth";
import { paths } from "@multica/core/paths";
import { workspaceListOptions } from "@multica/core/workspace";
import { Button } from "@multica/ui/components/ui/button";
import { cn } from "@multica/ui/lib/utils";
import { Activity, ArrowLeft, Bot, Boxes, CircleGauge, ClipboardList, LogOut, Settings2, ShieldCheck, Users } from "lucide-react";

const items = [
  [paths.admin.overview(), "实例总览", CircleGauge],
  [paths.admin.users(), "账号", Users],
  [paths.admin.workspaces(), "Workspace", Boxes],
  [paths.admin.issues(), "Issue", ClipboardList],
  [paths.admin.agents(), "Agent", Bot],
  [paths.admin.runtimes(), "Runtime", Boxes],
  [paths.admin.admins(), "管理员", ShieldCheck],
] as const;

export function AdminShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const user = useAuthStore((s) => s.user);
  const loading = useAuthStore((s) => s.isLoading);
  const logout = useAuthStore((s) => s.logout);
  const {data:workspaces=[]}=useQuery(workspaceListOptions());
  const workspaceHref=workspaces[0]?paths.workspace(workspaces[0].slug).issues():null;

  useEffect(() => {
    if (!loading && !user) router.replace(paths.login());
    else if (!loading && user?.is_instance_admin !== true) router.replace(paths.root());
  }, [loading, user, router]);

  if (loading || !user || user.is_instance_admin !== true) {
    return <div className="flex h-svh items-center justify-center text-muted-foreground"><Activity className="size-5 animate-pulse" /></div>;
  }

  return (
    <div className="flex h-svh bg-app-shell text-foreground">
      <aside className="hidden w-[252px] shrink-0 flex-col border-r border-sidebar-border bg-sidebar px-4 py-5 lg:flex">
        <div className="flex items-center gap-3 px-2 pb-8 pt-1">
          <div className="flex size-10 items-center justify-center rounded-2xl bg-sidebar-primary text-sidebar-primary-foreground shadow-sm"><ShieldCheck className="size-5" /></div>
          <div className="min-w-0"><div className="truncate font-heading text-title-sm font-semibold tracking-tight">Multica Admin</div><div className="mt-0.5 text-caption text-sidebar-foreground/65">实例管理中心</div></div>
        </div>
        <div className="mb-2 px-2 text-micro font-semibold uppercase tracking-[0.16em] text-sidebar-foreground/45">控制台</div>
        <nav aria-label="实例管理导航" className="space-y-1">
          {items.map(([href, label, Icon]) => {
            const active = pathname === href || pathname.startsWith(`${href}/`);
            return <Link key={href} href={href} className={cn("group flex h-10 items-center gap-3 rounded-xl px-3 text-body text-sidebar-foreground/70 transition-colors hover:bg-sidebar-accent hover:text-sidebar-accent-foreground", active && "bg-sidebar-primary font-medium text-sidebar-primary-foreground shadow-sm hover:bg-sidebar-primary hover:text-sidebar-primary-foreground")}><Icon className="size-4 shrink-0 opacity-80 transition-transform group-hover:translate-x-0.5" />{label}</Link>;
          })}
        </nav>
        <div className="mt-auto space-y-3">
          <div className="rounded-2xl border border-sidebar-border bg-sidebar-accent/55 p-3.5">
            <div className="mb-3 flex items-center gap-2 text-caption font-medium text-sidebar-foreground/70"><Settings2 className="size-3.5" />实例权限</div>
            <div className="truncate text-body font-medium">{user.name || user.email}</div>
            <div className="mt-0.5 truncate text-caption text-sidebar-foreground/60">{user.email}</div>
            <div className="mt-3 flex items-center gap-1.5 text-micro text-success"><span className="size-1.5 rounded-full bg-success" />管理员访问已启用</div>
          </div>
          <div className="space-y-1">
            {workspaceHref&&<Button variant="ghost" size="sm" className="w-full justify-start text-sidebar-foreground/70 hover:bg-sidebar-accent hover:text-sidebar-accent-foreground" render={<Link href={workspaceHref}/> }><ArrowLeft className="size-4"/>返回工作区</Button>}
            <Button variant="ghost" size="sm" className="w-full justify-start text-sidebar-foreground/70 hover:bg-sidebar-accent hover:text-sidebar-accent-foreground" onClick={() => { logout(); router.replace(paths.login()); }}><LogOut className="size-4" />退出登录</Button>
          </div>
        </div>
      </aside>
      <main className="min-w-0 flex-1 overflow-y-auto bg-page-canvas">
        <div className="sticky top-0 z-10 flex h-14 items-center justify-between border-b border-border/70 bg-page-canvas/90 px-5 backdrop-blur lg:px-8">
          <div className="flex items-center gap-2 text-caption text-muted-foreground"><Activity className="size-3.5 text-brand" /><span>实例运行控制台</span><span className="text-faint-foreground">/</span><span className="text-foreground">Multica</span></div>
          <div className="flex items-center gap-2 text-caption text-muted-foreground"><span className="size-1.5 rounded-full bg-success" />服务运行正常</div>
        </div>
        <nav aria-label="实例管理导航" className="flex gap-1 overflow-x-auto border-b border-border/70 bg-card px-4 py-2 lg:hidden">
          {items.map(([href, label, Icon]) => { const active = pathname === href || pathname.startsWith(`${href}/`); return <Link key={href} href={href} className={cn("flex shrink-0 items-center gap-2 rounded-lg px-3 py-2 text-caption text-muted-foreground", active && "bg-muted font-medium text-foreground")}><Icon className="size-3.5" />{label}</Link>; })}
        </nav>
        <div className="mx-auto max-w-[1500px] px-5 py-7 lg:px-8 lg:py-8">{children}</div>
      </main>
    </div>
  );
}
