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
import { Activity, ArrowLeft, Bot, Boxes, CircleGauge, ClipboardList, LogOut, Plus, Settings2, ShieldCheck, Users } from "lucide-react";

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
  // Admin users with no workspace membership see a "create workspace" entry
  // instead of "return to workspace" — keeps them in the product onboarding
  // path that NoAccessPage sends them to, rather than trapping them in admin
  // with no way out.
  const firstWorkspace=workspaces[0];

  // Only the issue detail route scrolls internally: its comment stream and
  // property panel own the scroll container so the floating up/down buttons
  // can track it. Every other admin page is a plain content flow, so the
  // shell scrolls for them — c20063301 dropped the shell's overflow to fix
  // the detail page and silently clipped the overview's charts.
  const detailRoute = /^\/admin\/issues\/[^/]+$/;
  const scrollsInternally = detailRoute.test(pathname);

  useEffect(() => {
    if (!loading && !user) router.replace(paths.login());
    else if (!loading && user?.is_instance_admin !== true) router.replace(paths.root());
  }, [loading, user, router]);

  if (loading || !user || user.is_instance_admin !== true) {
    return <div className="flex h-svh items-center justify-center text-muted-foreground"><Activity className="size-5 animate-pulse" /></div>;
  }

  return (
    <div className="dark flex h-svh bg-[#080b0a] text-white">
      <aside className="hidden w-[252px] shrink-0 flex-col border-r border-white/[0.11] bg-[linear-gradient(155deg,rgba(255,255,255,.07),rgba(255,255,255,.018)_48%,rgba(10,15,12,.72))] px-4 py-5 shadow-[inset_-1px_0_0_rgba(255,255,255,.035),inset_0_1px_0_rgba(255,255,255,.08)] backdrop-blur-2xl lg:flex">
        <div className="flex items-center gap-3 px-2 pb-8 pt-1">
          <div className="flex size-10 items-center justify-center rounded-2xl bg-sidebar-primary text-sidebar-primary-foreground shadow-sm"><ShieldCheck className="size-5" /></div>
          <div className="truncate font-heading text-title-sm font-semibold tracking-tight">Multica Admin</div>
        </div>
        <nav aria-label="实例管理导航" className="space-y-1">
          {items.map(([href, label, Icon]) => {
            const active = pathname === href || pathname.startsWith(`${href}/`);
            return <Link key={href} href={href} className={cn("group flex h-10 items-center gap-3 rounded-xl px-3 text-body text-white/60 transition-colors hover:bg-white/8 hover:text-white", active && "bg-white/12 font-medium text-white shadow-sm hover:bg-white/12 hover:text-white")}><Icon className="size-4 shrink-0 opacity-80 transition-transform group-hover:translate-x-0.5" />{label}</Link>;
          })}
        </nav>
        <div className="mt-auto space-y-3">
          <div className="rounded-2xl border border-white/[0.12] bg-[linear-gradient(145deg,rgba(255,255,255,.085),rgba(255,255,255,.025))] p-3.5 shadow-[inset_0_1px_0_rgba(255,255,255,.1),0_14px_35px_rgba(0,0,0,.2)] backdrop-blur-xl">
            <div className="mb-3 flex items-center gap-2 text-caption font-medium text-white/60"><Settings2 className="size-3.5" />实例权限</div>
            <div className="truncate text-body font-medium">{user.name || user.email}</div>
            <div className="mt-0.5 truncate text-caption text-white/45">{user.email}</div>
            <div className="mt-3 flex items-center gap-1.5 text-micro text-success"><span className="size-1.5 rounded-full bg-success" />管理员访问已启用</div>
          </div>
          <div className="space-y-1">
            {firstWorkspace
              ? <Button variant="ghost" size="sm" className="w-full justify-start text-white/60 hover:bg-white/8 hover:text-white" render={<Link href={paths.workspace(firstWorkspace.slug).issues()}/> }><ArrowLeft className="size-4"/>返回工作区</Button>
              : <Button variant="ghost" size="sm" className="w-full justify-start text-white/60 hover:bg-white/8 hover:text-white" render={<Link href={paths.newWorkspace()}/> }><Plus className="size-4"/>创建工作空间</Button>}
            <Button variant="ghost" size="sm" className="w-full justify-start text-white/60 hover:bg-white/8 hover:text-white" onClick={() => { logout(); router.replace(paths.login()); }}><LogOut className="size-4" />退出登录</Button>
          </div>
        </div>
      </aside>
      <main className="flex min-w-0 flex-1 flex-col overflow-hidden bg-[#080b0a]" style={{ backgroundImage: "radial-gradient(circle at 62% 18%, rgba(24,232,121,.055), transparent 27%)" }}>
        <nav aria-label="实例管理导航" className="flex gap-1 overflow-x-auto border-b border-white/[0.1] bg-[linear-gradient(100deg,rgba(255,255,255,.06),rgba(8,11,10,.78))] px-4 py-2 shadow-[inset_0_1px_0_rgba(255,255,255,.07)] backdrop-blur-2xl lg:hidden">
          {items.map(([href, label, Icon]) => { const active = pathname === href || pathname.startsWith(`${href}/`); return <Link key={href} href={href} className={cn("flex shrink-0 items-center gap-2 rounded-lg px-3 py-2 text-caption text-white/55", active && "bg-white/12 font-medium text-white")}><Icon className="size-3.5" />{label}</Link>; })}
        </nav>
        <div className={cn("mx-auto flex w-full min-w-0 max-w-[1500px] flex-1 flex-col px-5 py-7 lg:px-8 lg:py-8", scrollsInternally ? "h-full min-h-0" : "overflow-y-auto")}>{children}</div>
      </main>
    </div>
  );
}
