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
import { Activity, ArrowLeft, Bot, Boxes, CircleGauge, ClipboardList, LogOut, ShieldCheck, Users } from "lucide-react";

const items = [
  [paths.admin.overview(), "总览", CircleGauge],
  [paths.admin.tasks(), "Task", Activity],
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
    <div className="flex h-svh bg-background text-foreground">
      <aside className="flex w-60 shrink-0 flex-col border-r border-border bg-surface px-3 py-4">
        <div className="flex items-center gap-3 px-3 pb-7 pt-1">
          <div className="flex size-9 items-center justify-center rounded-xl bg-foreground text-background"><ShieldCheck className="size-5" /></div>
          <div><div className="font-heading text-title-sm font-semibold">Multica Admin</div><div className="text-caption text-muted-foreground">实例管理中心</div></div>
        </div>
        <nav className="space-y-1">
          {items.map(([href, label, Icon]) => {
            const active = pathname === href || pathname.startsWith(`${href}/`);
            return <Link key={href} href={href} className={cn("flex h-10 items-center gap-3 rounded-lg px-3 text-body text-muted-foreground transition-colors hover:bg-muted hover:text-foreground", active && "bg-muted font-medium text-foreground hover:text-foreground")}><Icon className="size-4" />{label}</Link>;
          })}
        </nav>
        <div className="mt-auto rounded-xl bg-muted/60 p-3">
          <div className="truncate text-body font-medium">{user.name || user.email}</div>
          <div className="truncate text-caption text-muted-foreground">{user.email}</div>
          {workspaceHref&&<Button variant="ghost" size="sm" className="mt-2 w-full justify-start" render={<Link href={workspaceHref}/> }><ArrowLeft className="size-4"/>返回工作区</Button>}
          <Button variant="ghost" size="sm" className="w-full justify-start" onClick={() => { logout(); router.replace(paths.login()); }}><LogOut className="size-4" />退出登录</Button>
        </div>
      </aside>
      <main className="min-w-0 flex-1 overflow-y-auto"><div className="mx-auto max-w-[1500px] px-8 py-8">{children}</div></main>
    </div>
  );
}
