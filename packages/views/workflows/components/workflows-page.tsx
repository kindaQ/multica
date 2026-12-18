"use client";

import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { AlertCircle, Workflow } from "lucide-react";
import { useWorkspaceId } from "@multica/core/hooks";
import { buildWorkflowGraph, workflowReleaseListOptions, workflowReleaseOptions, type WorkflowRelease } from "@multica/core/workflows";
import { Badge } from "@multica/ui/components/ui/badge";
import { Button } from "@multica/ui/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@multica/ui/components/ui/select";
import { Skeleton } from "@multica/ui/components/ui/skeleton";
import { CollectionPageHeader, CollectionPageState } from "../../layout/collection-page";
import { useT } from "../../i18n";
import { WorkflowStageDetail } from "./workflow-stage-detail";
import { WorkflowStageGraph } from "./workflow-stage-node";

function LoadError({retry}: {retry: () => void}) {
  const { t } = useT("workflows");
  return <CollectionPageState icon={AlertCircle} role="alert" tone="destructive" title={t(($) => $.load_error)}
    actions={<Button variant="outline" onClick={retry}>{t(($) => $.retry)}</Button>} />;
}

export function WorkflowsPage() {
  const wsId = useWorkspaceId();
  return <WorkspaceWorkflows key={wsId} wsId={wsId} />;
}

function WorkspaceWorkflows({wsId}: {wsId: string}) {
  const { t } = useT("workflows");
  const releasesQuery = useQuery(workflowReleaseListOptions(wsId));
  const releases = releasesQuery.data ?? [];
  const [selectedReleaseId, setSelectedReleaseId] = useState("");
  const activeReleaseId = releases.find(release => release.id === selectedReleaseId)?.id
    || releases.find(release => release.enabled === true)?.id || releases[0]?.id || "";
  const releaseQuery = useQuery(workflowReleaseOptions(wsId, activeReleaseId));
  const options = releases.map(release => ({value: release.id, label: `${release.name} · ${release.version}${release.enabled ? ` · ${t(($) => $.enabled)}` : ""}`}));
  if (releasesQuery.isError) return <LoadError retry={() => void releasesQuery.refetch()} />;
  if (releasesQuery.isPending) return <Skeleton className="m-6 h-64" />;
  if (releases.length === 0) return <CollectionPageState icon={Workflow} title={t(($) => $.empty.title)} description={t(($) => $.empty.description)} />;
  return <div className="flex min-h-0 flex-1 flex-col">
    <CollectionPageHeader icon={Workflow} title={t(($) => $.title)} actions={<div className="flex items-center gap-2">
      {releaseQuery.data && !releaseQuery.isError && <Badge variant={releaseQuery.data.enabled ? "secondary" : "outline"}>{releaseQuery.data.enabled ? t(($) => $.enabled) : t(($) => $.not_enabled)}</Badge>}
      <Select items={options} value={activeReleaseId} onValueChange={value => setSelectedReleaseId(value ?? "")}>
        <SelectTrigger className="w-44 sm:w-64" aria-label={t(($) => $.select_release)}><SelectValue /></SelectTrigger>
        <SelectContent>{options.map(option => <SelectItem key={option.value} value={option.value}>{option.label}</SelectItem>)}</SelectContent>
      </Select>
    </div>} />
    {releaseQuery.isError ? <LoadError retry={() => void releaseQuery.refetch()} />
      : releaseQuery.isPending ? <Skeleton className="m-6 h-64" />
      : releaseQuery.data && Object.keys(releaseQuery.data.definition.stages).length > 0
        ? <ReleaseGraph wsId={wsId} key={activeReleaseId} release={releaseQuery.data} />
        : <LoadError retry={() => void releaseQuery.refetch()} />}
  </div>;
}

function ReleaseGraph({release, wsId}: {release: WorkflowRelease; wsId: string}) {
  const { t } = useT("workflows");
  // 默认按发布定义的 flow 过滤，避免正常流程和简单流程混在同一张图上。
  // 其它变量保持"全部路径"，用户可按需收窄。
  const defaultFlow = release.definition.defaults?.flow;
  const [filters, setFilters] = useState<Record<string, string>>(() => {
    const initial: Record<string, string> = {};
    if (defaultFlow) initial.flow = defaultFlow;
    return initial;
  });
  const graph = useMemo(() => buildWorkflowGraph(release.definition, filters), [release.definition, filters]);
  const [selectedKey, setSelectedKey] = useState("");
  const selected = graph.nodes.find(node => node.key === selectedKey) ?? graph.nodes.find(node => node.isEntry) ?? graph.nodes[0];
  return <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-auto p-4 xl:flex-row">
    <div className="flex min-w-0 flex-1 flex-col gap-3">
      <div className="flex flex-wrap items-end gap-3">
        {Object.entries(release.definition.variables ?? {}).map(([key, values]) => <label key={key} className="flex flex-col gap-1 text-caption">
          <span>{key}</span>
          <Select items={[{value: "", label: t(($) => $.all_paths)}, ...values.map(value => ({value, label: value}))]} value={filters[key] ?? ""}
            onValueChange={value => setFilters(current => ({...current, [key]: value ?? ""}))}>
            <SelectTrigger className="min-w-36" aria-label={key}><SelectValue /></SelectTrigger>
            <SelectContent><SelectItem value="">{t(($) => $.all_paths)}</SelectItem>{values.map(value => <SelectItem key={value} value={value}>{value}</SelectItem>)}</SelectContent>
          </Select>
        </label>)}
        <span className="pb-2 text-caption text-muted-foreground">{t(($) => $.stages)} {graph.nodes.filter(node => !node.isTerminal).length} · {t(($) => $.edges)} {graph.edges.length}</span>
      </div>
      {Object.values(filters).some(Boolean) && <p className="text-caption text-muted-foreground">{t(($) => $.filter_hint)}</p>}
      <WorkflowStageGraph graph={graph} selectedKey={selected?.key ?? null} onSelect={setSelectedKey} />
      <details className="rounded-lg border p-3 text-caption">
        <summary className="cursor-pointer font-medium">{t(($) => $.configuration)}</summary>
        <dl className="mt-3 grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 break-all">
          <dt>{t(($) => $.defaults)}</dt><dd><code>{JSON.stringify(release.definition.defaults ?? {})}</code></dd>
          <dt>{t(($) => $.detail.issue_scope)}</dt><dd>{release.definition.issue_scope || "delivery"}</dd>
          <dt>{t(($) => $.context)}</dt><dd>{release.definition.context_file || t(($) => $.detail.none)}</dd>
          <dt>{t(($) => $.prepare)}</dt><dd>{release.definition.prepare || t(($) => $.detail.none)}</dd>
          <dt>{t(($) => $.role_instructions)}</dt><dd>{Object.entries({...release.definition.role_instructions, ...release.definition.auxiliary_roles}).map(([role, file]) => <div key={role}>{role}: <code>{file}</code></div>)}</dd>
          <dt>{t(($) => $.hash)}</dt><dd><code>{release.content_hash}</code></dd>
          <dt>{t(($) => $.detail.files)}</dt><dd>{release.files.map(file => <div key={file}><code>{file}</code></div>)}</dd>
        </dl>
      </details>
      {graph.unreachable.length > 0 && <p role="status" className="text-caption text-muted-foreground">{t(($) => $.unreachable_hint)} {graph.unreachable.join(", ")}</p>}
    </div>
    <aside className="w-full shrink-0 rounded-lg border p-4 xl:w-80">
      {selected && <WorkflowStageDetail key={selected.key} wsId={wsId} release={release} node={selected} nodes={graph.nodes} edges={graph.edges} onSelect={setSelectedKey} />}
    </aside>
  </div>;
}
