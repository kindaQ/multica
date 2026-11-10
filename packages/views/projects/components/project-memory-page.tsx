"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useWorkspaceId } from "@multica/core/hooks";
import { useWorkspacePaths } from "@multica/core/paths";
import { projectDetailOptions, projectMemoriesOptions, useProjectMemoryMutations } from "@multica/core/projects";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { AppLink } from "../../navigation";
import { BreadcrumbHeader } from "../../layout/breadcrumb-header";
import { PAGE_GUTTER, PAGE_RAIL } from "../../layout/page-header";
import { useT } from "../../i18n";
import { MemoryCard } from "./project-memory-card";

export function ProjectMemoryPage({ projectId }: { projectId: string }) {
  return <MemoryPageContent key={projectId} projectId={projectId} />;
}

export function SharedMemoryPage() {
  const wsId = useWorkspaceId();
  return <MemoryPageContent key={wsId} />;
}

function MemoryPageContent({ projectId }: { projectId?: string }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const paths = useWorkspacePaths();
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [request, setRequest] = useState("");
  const [submitted, setSubmitted] = useState(false);
  const project = useQuery({ ...projectDetailOptions(wsId, projectId ?? ""), enabled: !!projectId });
  const memories = useQuery({ ...projectMemoriesOptions(wsId, projectId, search, offset), enabled: !projectId || !!project.data });
  const mutations = useProjectMemoryMutations(wsId, projectId);
  const job = memories.data?.jobs[0];
  return (
    <div className="flex h-full min-h-0 flex-col">
      <BreadcrumbHeader
        segments={[
          { href: paths.projects(), label: t(($) => $.page.title) },
          ...(project.data && projectId ? [{ href: paths.projectDetail(projectId), label: project.data.title, className: "min-w-0 truncate" }] : []),
        ]}
        leaf={<h1 className="shrink-0 font-medium">{projectId ? t(($) => $.memory.title) : t(($) => $.memory.shared_title)}</h1>}
      />
      {projectId && project.isPending ? <p className={`${PAGE_GUTTER} py-6`} role="status">{t(($) => $.memory.loading)}</p> : projectId && project.isError ? (
        <div className={`${PAGE_GUTTER} space-y-3 py-6`} role="alert">
          <p>{project.error.message}</p>
          <Button variant="outline" onClick={() => void project.refetch()}>{t(($) => $.memory.retry)}</Button>
        </div>
      ) : (
        <div className={`${PAGE_RAIL} ${PAGE_GUTTER} min-h-0 flex-1 overflow-y-auto py-6 lg:grid lg:grid-cols-[minmax(0,1fr)_340px] lg:gap-6 lg:overflow-hidden`}>
          <section className="min-w-0 space-y-4 lg:flex lg:min-h-0 lg:flex-col lg:space-y-0 lg:gap-4">
            <Input className="shrink-0" aria-label={t(($) => $.memory.search)} placeholder={t(($) => $.memory.search)} value={search} onChange={(e) => { setSearch(e.target.value); setOffset(0); }} />
            <div className="space-y-4 lg:min-h-0 lg:flex-1 lg:overflow-y-auto lg:pr-2">
              {projectId && <h2 className="text-body font-medium">{t(($) => $.memory.title)}</h2>}
              {memories.isPending && <p role="status">{t(($) => $.memory.loading)}</p>}
              {memories.isError && <p role="alert">{t(($) => $.memory.load_failed)} <Button variant="outline" size="sm" onClick={() => void memories.refetch()}>{t(($) => $.memory.retry)}</Button></p>}
              {memories.isSuccess && memories.data.entries.length === 0 && <p className="py-8 text-body text-muted-foreground">{t(($) => $.memory.empty)}</p>}
              <ul className="space-y-4">
                {memories.data?.entries.map((entry) => <li key={entry.id}><MemoryCard projectId={projectId} memory={entry} /></li>)}
              </ul>
              {(offset > 0 || memories.data?.has_more) && <div className="flex gap-2">
                <Button variant="outline" size="sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 100))}>{t(($) => $.memory.previous)}</Button>
                <Button variant="outline" size="sm" disabled={!memories.data?.has_more} onClick={() => setOffset(offset + 100)}>{t(($) => $.memory.next)}</Button>
              </div>}
              {projectId && <SharedMemories key={search} search={search} />}
            </div>
          </section>
          <aside className="mt-6 min-w-0 space-y-4 rounded-lg bg-muted/40 p-4 lg:mt-0 lg:overflow-y-auto">
            <form className="space-y-4" onSubmit={async (e) => { e.preventDefault(); setSubmitted(false); try { await mutations.request.mutateAsync(request); setRequest(""); setSubmitted(true); } catch { /* Mutation error is rendered below. */ } }}>
              <label className="flex flex-col gap-3 text-body font-medium">{t(($) => $.memory.request_label)}<Textarea className="min-h-64 resize-y bg-background font-normal leading-relaxed" rows={12} value={request} maxLength={8000} onChange={(e) => { setRequest(e.target.value); setSubmitted(false); }} /></label>
              <Button className="w-full" type="submit" disabled={!request.trim() || mutations.request.isPending} aria-busy={mutations.request.isPending}>{t(($) => $.memory.request)}</Button>
              {submitted && <p role="status" className="text-body-sm">{t(($) => $.memory.queued)}</p>}
              {mutations.request.isError && <p role="alert" className="text-body-sm text-destructive">{mutations.request.error.message}</p>}
            </form>
            {job && <p className="text-body-sm text-muted-foreground" role="status">{t(($) => $.memory.latest_job)}: {t(($) => $.memory.jobs[job.state])}{job.error && <span className="block text-destructive">{job.error}</span>}</p>}
            {memories.data?.manager_id ? <AppLink className="inline-block text-body-sm text-muted-foreground underline" href={paths.agentDetail(memories.data.manager_id)}>{t(($) => $.memory.manager)}</AppLink> : <p className="text-body-sm text-muted-foreground">{t(($) => $.memory.manager_pending)}</p>}
          </aside>

        </div>
      )}
    </div>
  );
}

function SharedMemories({ search }: { search: string }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const paths = useWorkspacePaths();
  const [offset, setOffset] = useState(0);
  const memories = useQuery(projectMemoriesOptions(wsId, undefined, search, offset));
  return <section className="space-y-4" aria-label={t(($) => $.memory.shared_title)}>
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="text-body font-medium">{t(($) => $.memory.shared_title)}</h2>
      <AppLink className="text-body-sm underline" href={paths.sharedMemories()}>{t(($) => $.memory.manage_shared)}</AppLink>
    </div>
    {memories.isPending && <p role="status">{t(($) => $.memory.loading)}</p>}
    {memories.isError && <p role="alert">{t(($) => $.memory.load_failed)} <Button variant="outline" size="sm" onClick={() => void memories.refetch()}>{t(($) => $.memory.retry)}</Button></p>}
    {memories.isSuccess && memories.data.entries.length === 0 && <p className="text-body-sm text-muted-foreground">{t(($) => $.memory.empty)}</p>}
    <ul className="space-y-4">{memories.data?.entries.map((entry) => <li key={entry.id}><MemoryCard memory={entry} /></li>)}</ul>
    {(offset > 0 || memories.data?.has_more) && <div className="flex gap-2">
      <Button variant="outline" size="sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 100))}>{t(($) => $.memory.previous)}</Button>
      <Button variant="outline" size="sm" disabled={!memories.data?.has_more} onClick={() => setOffset(offset + 100)}>{t(($) => $.memory.next)}</Button>
    </div>}
  </section>;
}
