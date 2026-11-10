"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useWorkspaceId } from "@multica/core/hooks";
import { useWorkspacePaths } from "@multica/core/paths";
import { projectMemoryCountOptions, projectMemoriesOptions, useProjectMemoryMutations } from "@multica/core/projects";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { Dialog, DialogTrigger, DialogContent, DialogHeader, DialogTitle } from "@multica/ui/components/ui/dialog";
import { AppLink } from "../../navigation";
import { useT } from "../../i18n";
import { MemoryCard } from "./project-memory-card";

export function ProjectMemorySection({ projectId, projectTitle, preview }: { projectId: string; projectTitle?: string; preview?: string }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const paths = useWorkspacePaths();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [request, setRequest] = useState("");
  const [submitted, setSubmitted] = useState(false);
  const memoryCount = useQuery({ ...projectMemoryCountOptions(wsId, projectId), enabled: preview === undefined || open });
  const memories = useQuery({ ...projectMemoriesOptions(wsId, projectId, search, offset), enabled: open });
  const mutations = useProjectMemoryMutations(wsId, projectId);
  const job = memories.data?.jobs[0];
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      {preview !== undefined ? (
        <DialogTrigger render={<Button variant="ghost" size="sm" className="w-full min-w-0 justify-start px-0 font-normal text-muted-foreground" />} aria-label={t(($) => $.memory.open_project, { project: projectTitle ?? "" })}>
          <span className="truncate">{preview || t(($) => $.memory.none)}</span>
        </DialogTrigger>
      ) : (
        <DialogTrigger render={<Button variant="ghost" size="sm" className="h-auto w-full flex-col items-start gap-2 py-2 text-left" />}>
          <span>{t(($) => $.memory.title)}</span>
          <span className="text-caption font-normal text-muted-foreground" aria-live="polite">
            {memoryCount.data ? t(($) => $.memory.count, { count: memoryCount.data.count }) : memoryCount.isError ? t(($) => $.memory.count_failed) : t(($) => $.memory.loading)}
          </span>
        </DialogTrigger>
      )}
      <DialogContent className="flex h-[90dvh] max-h-[calc(100dvh-2rem)] flex-col gap-5 overflow-hidden p-6 sm:max-w-[min(1200px,calc(100vw-3rem))]">
        <DialogHeader className="shrink-0 pr-8">
          <DialogTitle>{t(($) => $.memory.title)}{projectTitle && <span className="ml-3 text-body font-normal text-muted-foreground">{projectTitle}</span>}</DialogTitle>
        </DialogHeader>
        <div className="min-h-0 flex-1 overflow-y-auto lg:grid lg:grid-cols-[minmax(0,1fr)_320px] lg:gap-6 lg:overflow-hidden">
          <section className="min-w-0 space-y-4 lg:flex lg:min-h-0 lg:flex-col lg:space-y-0 lg:gap-4">
            <Input className="shrink-0" aria-label={t(($) => $.memory.search)} placeholder={t(($) => $.memory.search)} value={search} onChange={(e) => { setSearch(e.target.value); setOffset(0); }} />
            <div className="space-y-4 lg:min-h-0 lg:flex-1 lg:overflow-y-auto lg:pr-2">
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
      </DialogContent>
    </Dialog>
  );
}
