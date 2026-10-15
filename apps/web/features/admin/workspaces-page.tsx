"use client";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { instanceAdminKeys, instanceWorkspacesOptions, setInstanceWorkspaceDefaultVisibleOptions } from "@multica/core/admin";
import type { InstanceWorkspace } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Switch } from "@multica/ui/components/ui/switch";
import { AdminDate, AdminResourcePage, type AdminColumn } from "./resource-page";

/**
 * Toggle for the per-workspace `default_visible` flag. The admin issue surface
 * reads this on first load to seed its workspace filter, so flipping it
 * invalidates the workspaces list (the flag is the data) and the issues list
 * (the surface will reseed on next mount).
 */
function DefaultVisibleSwitch({ row }: { row: InstanceWorkspace }) {
  const queryClient = useQueryClient();
  const mutation = useMutation({
    ...setInstanceWorkspaceDefaultVisibleOptions(),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: instanceAdminKeys.all });
    },
  });
  const busy = mutation.isPending;
  return (
    <Switch
      checked={row.default_visible}
      disabled={busy}
      onCheckedChange={(next) => mutation.mutate({ workspaceId: row.id, defaultVisible: next })}
      aria-label={`将 ${row.name} 设为默认展示`}
    />
  );
}

const columns: AdminColumn<InstanceWorkspace>[] = [
  { key: "workspace", label: "Workspace", render: (r) => <div><Link href={paths.admin.workspace(r.id)} className="font-medium hover:underline">{r.name}</Link><div className="text-caption text-muted-foreground">/{r.slug} · {r.issue_prefix}</div></div> },
  { key: "default_visible", label: "默认展示", render: (r) => <DefaultVisibleSwitch row={r} /> },
  { key: "owner", label: "Owner 账号", render: (r) => r.owner_id ? <div><Link href={paths.admin.user(r.owner_id)} className="font-medium hover:underline">{r.owner_name || r.owner_email}</Link>{r.owner_name && <div className="text-caption text-muted-foreground">{r.owner_email}</div>}</div> : "—" },
  { key: "members", label: "成员", render: (r) => r.member_count }, { key: "agents", label: "Agent", render: (r) => r.agent_count }, { key: "issues", label: "Issue", render: (r) => <Link href={`${paths.admin.issues()}?workspace_id=${r.id}`} className="hover:underline">{r.issue_count}</Link> }, { key: "runtimes", label: "Runtime", render: (r) => r.runtime_count }, { key: "tasks", label: "任务", render: (r) => <Link href={`${paths.admin.issues()}?workspace_id=${r.id}`} className="hover:underline">{r.task_count}</Link> }, {key:"tokens",label:"Token",render:r=>r.token_count.toLocaleString()}, { key: "updated", label: "最近更新", render: (r) => <AdminDate value={r.updated_at} /> },
];

export function AdminWorkspacesPage() {
  const params = useSearchParams();
  const userId = params.get("user_id") ?? "";
  const userName = params.get("user_name") ?? "";
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(0);
  const q = useQuery(instanceWorkspacesOptions(search, page * 100, 100, "", userId));
  return (
    <AdminResourcePage
      title={userId && userName ? `${userName} 的 Workspace` : "Workspace"}
      rows={q.data ?? []}
      columns={columns}
      loading={q.isLoading}
      search={search}
      onSearch={(v) => { setSearch(v); setPage(0); }}
      page={page}
      onPage={setPage}
    />
  );
}
