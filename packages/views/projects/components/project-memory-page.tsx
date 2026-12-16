"use client";

import type { api } from "@multica/core/api";
import { useMemo, useState } from "react";
import { taskMessagesOptions } from "@multica/core/chat/queries";
import { useQueries, useQuery } from "@tanstack/react-query";
import { BookOpenText, History, Plus, Search } from "@multica/ui/icons";
import { useWorkspaceId } from "@multica/core/hooks";
import { useCurrentWorkspace, useWorkspacePaths } from "@multica/core/paths";
import { useCurrentMember } from "@multica/core/permissions";
import { useProjectMemoryMutations, projectDetailOptions, projectListOptions, projectMemoryCountOptions, projectMemoriesOptions } from "@multica/core/projects";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Markdown } from "@multica/ui/markdown";
import { cn } from "@multica/ui/lib/utils";
import { AppLink, useNavigation } from "../../navigation";
import { PageHeader } from "../../layout/page-header";
import { useT } from "../../i18n";
import { AgentTranscriptDialog, buildTimeline } from "../../common/task-transcript";
import { MemoryCard } from "./project-memory-card";
import { MemoryRequestForm } from "./memory-request-form";
import { MemoryLoadingHelp } from "./memory-loading-help";
import { ClearWorkspaceMemoriesButton, MemoryAutoExtractionSwitch } from "./memory-settings-controls";

export function ProjectMemoryPage({ projectId }: { projectId: string }) {
  const wsId = useWorkspaceId();
  return <MemoryPageContent key={`${wsId}:${projectId}`} projectId={projectId} />;
}

export function SharedMemoryPage() {
  const wsId = useWorkspaceId();
  const { searchParams } = useNavigation();
  const globalOnly = searchParams.get("scope") === "global";
  return <MemoryPageContent key={`${wsId}:${globalOnly}`} globalOnly={globalOnly} />;
}

type MemoryJob = Awaited<ReturnType<typeof api.listProjectMemories>>["jobs"][number];

type Scope = { id: string; label: string; projectId?: string };

function MemoryPageContent({ projectId, globalOnly = false }: { projectId?: string; globalOnly?: boolean }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const workspace = useCurrentWorkspace();
  const { role } = useCurrentMember(wsId);
  const canManage = role === "owner" || role === "admin";
  const paths = useWorkspacePaths();
  const [search, setSearch] = useState("");
  const [adding, setAdding] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const projects = useQuery(projectListOptions(wsId));
  const project = useQuery({ ...projectDetailOptions(wsId, projectId ?? ""), enabled: !!projectId });
  const scopes: Scope[] = [
    { id: "global", label: t(($) => $.memory.global_title) },
    ...(projects.data ?? []).map((p) => ({ id: p.id, label: p.title, projectId: p.id })),
  ];
  const counts = useQueries({ queries: scopes.map((scope) => projectMemoryCountOptions(wsId, scope.projectId)) });
  const selected = projectId ? project.data?.id ?? projectId : globalOnly ? "global" : "all";
  const all = selected === "all";
  const countFailed = counts.some((query) => query.isError);
  const total = projects.isSuccess && counts.every((query) => query.isSuccess)
    ? counts.reduce((sum, query) => sum + (query.data?.count ?? 0), 0) : undefined;
  const title = projectId ? project.data?.title ?? t(($) => $.memory.title) : globalOnly ? t(($) => $.memory.global_title) : t(($) => $.memory.all);
  const selectedScopes = all ? scopes
    : scopes.filter((scope) => scope.id === selected);
  // A direct project visit remains usable while the project directory loads.
  if (project.data && !selectedScopes.some((scope) => scope.id === project.data.id)) {
    selectedScopes.push({ id: project.data.id, projectId: project.data.id, label: project.data.title });
  }
  const blocked = !!projectId && !project.data;
  const managerQuery = useQuery({ ...projectMemoriesOptions(wsId, project.data?.id ?? projectId), enabled: !blocked });
  const scopeLink = (scope: Scope | undefined, count: number | undefined) => {
    const id = scope?.id ?? "all";
    return <AppLink
      key={id}
      href={scope?.projectId ? paths.projectMemories(scope.projectId) : `${paths.memories()}${scope ? "?scope=global" : ""}`}
      aria-current={selected === id ? "page" : undefined}
      className={cn("flex min-w-0 items-center justify-between gap-3 rounded-md px-3 py-2 text-label text-muted-foreground hover:bg-accent hover:text-accent-foreground", selected === id && "bg-accent font-medium text-accent-foreground")}
    >
      <span className="min-w-0 break-words">{scope?.label ?? t(($) => $.memory.all)}</span>
      <span className="shrink-0 text-caption tabular-nums">{count ?? "—"}</span>
    </AppLink>;
  };
  return <div className="flex h-full min-h-0 flex-col">
    <PageHeader>
      <div className="flex min-w-0 flex-1 items-center gap-2">
        <h1 className="mr-2 flex shrink-0 items-center gap-2 text-body font-medium"><BookOpenText className="size-4" />{t(($) => $.memory.page_title)}</h1>
        {workspace && <MemoryAutoExtractionSwitch workspace={workspace} canManage={canManage} />}
      </div>
      {managerQuery.data?.manager_id && <AppLink className="shrink-0 text-label text-muted-foreground underline" href={paths.agentDetail(managerQuery.data.manager_id)}>{t(($) => $.memory.manager)}</AppLink>}
      <MemoryLoadingHelp />
    </PageHeader>
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto md:flex-row md:overflow-hidden">
      <nav aria-label={t(($) => $.memory.scope_navigation)} className="flex shrink-0 flex-col border-b p-3 md:w-56 md:border-r md:border-b-0">
        <div className="space-y-1 md:min-h-0 md:flex-1 md:overflow-y-auto">
          {scopeLink(undefined, total)}
          {scopeLink(scopes[0], counts[0]?.data?.count)}
          <h2 className="px-3 pt-5 pb-2 text-caption font-medium text-muted-foreground">{t(($) => $.memory.title)}</h2>
          {projects.isPending && <p className="px-3 text-label" role="status">{t(($) => $.memory.loading)}</p>}
          {projects.isError && <div className="space-y-2 px-3" role="alert"><p className="text-label">{projects.error.message}</p><Button variant="outline" size="sm" onClick={() => void projects.refetch()}>{t(($) => $.memory.retry)}</Button></div>}
          {scopes.slice(1).map((scope, index) => scopeLink(scope, counts[index + 1]?.data?.count))}
          {countFailed && <div className="space-y-2 px-3 pt-3" role="alert"><p className="text-label">{t(($) => $.memory.count_failed)}</p><Button variant="outline" size="sm" onClick={() => counts.filter((query) => query.isError).forEach((query) => void query.refetch())}>{t(($) => $.memory.retry)}</Button></div>}
        </div>
        {workspace && <div className="pt-6"><ClearWorkspaceMemoriesButton workspace={workspace} canManage={canManage} /></div>}
      </nav>
      <main className="min-w-0 flex-1 p-4 md:overflow-y-auto md:p-6">
        <div className="mx-auto max-w-5xl space-y-5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="min-w-0 break-words text-title font-medium">{title}</h2>
            <div className="flex items-center gap-2">
              <Button variant={historyOpen ? "secondary" : "outline"} disabled={blocked} onClick={() => setHistoryOpen(!historyOpen)} aria-expanded={historyOpen} aria-controls="memory-review-history"><History />{t(($) => $.memory.review_history)}</Button>
              <Button onClick={() => setAdding(true)} disabled={blocked || adding} aria-expanded={adding} aria-controls="memory-request-form"><Plus />{t(($) => $.memory.add)}</Button>
            </div>
          </div>
          <p className="text-label text-muted-foreground">{projectId ? t(($) => $.memory.project_effect) : t(($) => $.memory.global_effect)}</p>
          {adding && <MemoryRequestForm projectId={project.data?.id} projects={projects.data ?? []} onCancel={() => setAdding(false)} />}
          <div className="relative"><Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" /><Input className="pl-9" aria-label={t(($) => $.memory.search)} placeholder={t(($) => $.memory.search)} value={search} onChange={(event) => setSearch(event.target.value)} /></div>
          {blocked && (project.isError ? <div role="alert" className="space-y-3"><p>{project.error.message}</p><Button variant="outline" onClick={() => void project.refetch()}>{t(($) => $.memory.retry)}</Button></div> : <p role="status">{t(($) => $.memory.loading)}</p>)}
          {!blocked && <MemoryScopeResults key={`${selected}:${search}`} scopes={selectedScopes} search={search} all={all} directoryReady={!all || projects.isSuccess} historyOpen={historyOpen} onRefineQueued={() => setHistoryOpen(true)} />}
        </div>
      </main>
    </div>
  </div>;
}

function MemoryScopeResults({ scopes, search, all, directoryReady, historyOpen, onRefineQueued }: { scopes: Scope[]; search: string; all: boolean; directoryReady: boolean; historyOpen: boolean; onRefineQueued: () => void }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const [offsets, setOffsets] = useState<Record<string, number>>({});
  const queries = useQueries({ queries: scopes.map((scope) => projectMemoriesOptions(wsId, scope.projectId, search, offsets[scope.id] ?? 0)) });
  const empty = directoryReady && queries.every((query) => query.isSuccess && query.data.entries.length === 0);
  const reviews = scopes.flatMap((scope, index) => (queries[index]?.data?.jobs ?? []).map((job) => ({ job, scope })))
    .sort((a, b) => reviewTime(b.job) - reviewTime(a.job) || a.job.id.localeCompare(b.job.id));
  return <div className="space-y-6">
    {historyOpen && <MemoryReviewHistory reviews={reviews} loading={!directoryReady || queries.some((query) => query.isPending)} />}
    {empty && <p className="py-8 text-body text-muted-foreground">{t(($) => $.memory.empty)}</p>}
    {scopes.map((scope, index) => {
      const query = queries[index]!;
      const offset = offsets[scope.id] ?? 0;
      if (query.isSuccess && !query.data.entries.length && offset === 0) return null;

      return <section key={scope.id} aria-label={scope.label} className="space-y-4">
        {query.isPending && <p role="status">{scope.label} · {t(($) => $.memory.loading)}</p>}
        {query.isError && <div role="alert" className="space-y-2"><p>{scope.label} · {t(($) => $.memory.load_failed)}</p><Button variant="outline" size="sm" onClick={() => void query.refetch()}>{t(($) => $.memory.retry)}</Button></div>}
        <ul className="space-y-4">{query.data?.entries.map((entry) => <li key={entry.id}><MemoryCard projectId={scope.projectId} memory={entry} scopeLabel={scope.label} jobs={query.data.jobs} onRefineQueued={onRefineQueued} /></li>)}</ul>
        {(offset > 0 || query.data?.has_more) && <div className="flex flex-wrap items-center gap-2" aria-label={scope.label}>
          {all && <span className="text-label text-muted-foreground">{scope.label}</span>}
          <Button variant="outline" size="sm" disabled={offset === 0} onClick={() => setOffsets({ ...offsets, [scope.id]: Math.max(0, offset - 100) })}>{t(($) => $.memory.previous)}</Button>
          <Button variant="outline" size="sm" disabled={!query.data?.has_more} onClick={() => setOffsets({ ...offsets, [scope.id]: offset + 100 })}>{t(($) => $.memory.next)}</Button>
        </div>}
      </section>;
    })}
  </div>;
}

function reviewTime(job: MemoryJob) {
  const time = Date.parse(job.executed_at || job.created_at);
  return Number.isFinite(time) ? time : 0;
}

function MemoryReviewHistory({ reviews, loading }: { reviews: { job: MemoryJob; scope: Scope }[]; loading: boolean }) {
  const { t } = useT("projects");
  const [limit, setLimit] = useState(10);
  return <section id="memory-review-history" aria-label={t(($) => $.memory.review_history)} className="space-y-3 rounded-lg border p-4">
    <h3 className="text-label font-medium">{t(($) => $.memory.review_history)}</h3>
    <div className="max-h-[60vh] space-y-3 overflow-y-auto">
      {loading && <p role="status">{t(($) => $.memory.loading)}</p>}
      {!loading && !reviews.length && <p className="text-label text-muted-foreground">{t(($) => $.memory.history_empty)}</p>}
      <ul className="space-y-3">{reviews.slice(0, limit).map(({ job, scope }) => <MemoryReviewRow key={job.id} job={job} scope={scope} />)}</ul>
      {reviews.length > limit && <Button variant="outline" size="sm" onClick={() => setLimit(limit + 10)}>{t(($) => $.memory.history_more)}</Button>}
    </div>
  </section>;
}

function MemoryReviewRow({ job, scope }: { job: MemoryJob; scope: Scope }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const { retry } = useProjectMemoryMutations(wsId, scope.projectId);
  const [open, setOpen] = useState(false);
  const transcript = useQuery({ ...taskMessagesOptions(job.task_id ?? ""), enabled: open && !!job.task_id, staleTime: 0 });
  const items = useMemo(() => buildTimeline(transcript.data ?? []), [transcript.data]);
  const changes = job.changes ?? [];
  const time = job.executed_at || job.created_at;
  const validTime = time && Number.isFinite(Date.parse(time));
  const finished = job.state === "completed" || job.state === "submitted";
  const actions = ["created", "updated", "deleted"] as const;
  return <li className="space-y-2 rounded-lg border p-3 text-label">
    <p className="text-caption text-muted-foreground">{scope.label}</p>
    <div className="flex flex-wrap items-start justify-between gap-2">
      <div className="min-w-0 flex-1 space-y-1">
        <p className="break-words font-medium text-foreground">{t(($) => $.memory.source_kinds[job.source_kind ?? "unknown"])}{job.source_title && ` · ${job.source_title}`}</p>
        {validTime && <time className="text-caption text-muted-foreground" dateTime={time}>{new Date(time).toLocaleString()}</time>}
      </div>
      {job.run && <Button variant="ghost" size="sm" onClick={() => setOpen(true)}>{t(($) => $.memory.run_details)}</Button>}
    </div>
    {!finished && <p role="status">{t(($) => $.memory.jobs[job.state])}</p>}
    {actions.map((action) => {
      const items = changes.filter((change) => change.action === action);
      return items.length > 0 && <div key={action}>
        <p className="font-medium text-foreground">{t(($) => $.memory.change_counts[action], { count: items.length })}</p>
        <ul className="list-inside list-disc break-words">{items.map((item) => <li key={item.memory_id}>{item.title}
          {item.action === "updated" && typeof item.before_content === "string" && typeof item.after_content === "string" && <details className="mt-2 rounded-md border bg-background p-3">
            <summary className="cursor-pointer text-label">{t(($) => $.memory.compare)}</summary>
            <div className="mt-3 grid gap-3 md:grid-cols-2">
              <div className="min-w-0 space-y-2"><p className="font-medium">{t(($) => $.memory.before)}</p>{item.before_title && item.before_title !== item.title && <p className="break-words">{item.before_title}</p>}<Markdown className="break-words text-body-sm" mode="full">{item.before_content}</Markdown></div>
              <div className="min-w-0 space-y-2"><p className="font-medium">{t(($) => $.memory.after)}</p>{item.before_title && item.before_title !== item.title && <p className="break-words">{item.title}</p>}<Markdown className="break-words text-body-sm" mode="full">{item.after_content}</Markdown></div>
            </div>
          </details>}
        </li>)}</ul>
      </div>;
    })}
    {finished && job.result_available === true && changes.length === 0 && <p>{t(($) => $.memory.no_changes)}</p>}
    {finished && job.result_available !== true && <p className="line-clamp-3 whitespace-pre-wrap break-words">{job.result_text || t(($) => $.memory.result_in_run)}</p>}
    {job.state === "waiting_idle" && job.available_at && Number.isFinite(Date.parse(job.available_at)) && <p>{t(($) => $.memory.scheduled_for)} <time dateTime={job.available_at}>{new Date(job.available_at).toLocaleString()}</time></p>}
    {job.error && <p className="break-words text-destructive">{job.error}</p>}
    {job.state === "failed" && <div className="space-y-2">
      <p className="text-caption">{t(($) => $.memory.retry_source_hint)}</p>
      <Button size="sm" variant="outline" disabled={retry.isPending} onClick={() => retry.mutate(job.id)}>{t(($) => job.source_kind === "manual" ? $.memory.retry_request : $.memory.retry_conversation)}</Button>
    </div>}
    {retry.isError && <p role="alert" className="text-destructive">{retry.error.message}</p>}
    {job.run && open && <AgentTranscriptDialog task={job.run} items={items} agentName={t(($) => $.memory.manager)} open={open} onOpenChange={setOpen} isLive={job.state === "running"}
      contentState={transcript.isPending ? <p role="status">{t(($) => $.memory.loading)}</p> : transcript.isError ? <div role="alert"><p>{t(($) => $.memory.load_failed)}</p><Button variant="outline" onClick={() => void transcript.refetch()}>{t(($) => $.memory.retry)}</Button></div> : undefined} />}
  </li>;
}
