"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useWorkspaceId } from "@multica/core/hooks";
import { useWorkspacePaths } from "@multica/core/paths";
import { projectMemoryCountOptions, projectMemoriesOptions, useProjectMemoryMutations, type ProjectMemory } from "@multica/core/projects";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { Dialog, DialogTrigger, DialogContent, DialogHeader, DialogTitle, DialogFooter } from "@multica/ui/components/ui/dialog";
import { AppLink } from "../../navigation";
import { useT } from "../../i18n";

export function ProjectMemorySection({ projectId }: { projectId: string }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const paths = useWorkspacePaths();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [request, setRequest] = useState("");
  const [submitted, setSubmitted] = useState(false);
  const memoryCount = useQuery(projectMemoryCountOptions(wsId, projectId));
  const memories = useQuery({ ...projectMemoriesOptions(wsId, projectId, search, offset), enabled: open });
  const mutations = useProjectMemoryMutations(wsId, projectId);
  const job = memories.data?.jobs[0];
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button variant="ghost" size="sm" className="h-auto w-full flex-col items-start gap-2 py-2 text-left" />}>
        <span>{t(($) => $.memory.title)}</span>
        <span className="text-caption font-normal text-muted-foreground" aria-live="polite">
          {memoryCount.data
            ? t(($) => $.memory.count, { count: memoryCount.data.count })
            : memoryCount.isError
              ? t(($) => $.memory.count_failed)
              : t(($) => $.memory.loading)}
        </span>
      </DialogTrigger>
      <DialogContent className="sm:max-w-2xl max-h-[85dvh] flex flex-col overflow-hidden">
        <DialogHeader><DialogTitle>{t(($) => $.memory.title)}</DialogTitle></DialogHeader>
        <div className="min-h-0 overflow-y-auto space-y-4">
          {memories.data?.manager_id ? <AppLink className="text-body-sm underline" href={paths.agentDetail(memories.data.manager_id)}>{t(($) => $.memory.manager)}</AppLink> : <p className="text-body-sm text-muted-foreground">{t(($) => $.memory.manager_pending)}</p>}
          <Input aria-label={t(($) => $.memory.search)} placeholder={t(($) => $.memory.search)} value={search} onChange={(e) => { setSearch(e.target.value); setOffset(0); }} />
          {memories.isPending && <p role="status">{t(($) => $.memory.loading)}</p>}
          {memories.isError && <p role="alert">{t(($) => $.memory.load_failed)} <Button variant="outline" size="sm" onClick={() => void memories.refetch()}>{t(($) => $.memory.retry)}</Button></p>}
          {memories.isSuccess && memories.data.entries.length === 0 && <p className="text-body-sm text-muted-foreground">{t(($) => $.memory.empty)}</p>}
          <ul className="space-y-2">
            {memories.data?.entries.map((entry) => <li key={entry.id}><MemoryEditor projectId={projectId} memory={entry} /></li>)}
          </ul>
          {(offset > 0 || memories.data?.has_more) && <div className="flex gap-2">
            <Button variant="outline" size="sm" disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - 100))}>{t(($) => $.memory.previous)}</Button>
            <Button variant="outline" size="sm" disabled={!memories.data?.has_more} onClick={() => setOffset(offset + 100)}>{t(($) => $.memory.next)}</Button>
          </div>}
          <form className="space-y-2" onSubmit={async (e) => { e.preventDefault(); setSubmitted(false); try { await mutations.request.mutateAsync(request); setRequest(""); setSubmitted(true); } catch { /* Mutation error is rendered below. */ } }}>
            <label className="text-body-sm flex flex-col gap-2">{t(($) => $.memory.request_label)}<Textarea value={request} maxLength={8000} onChange={(e) => setRequest(e.target.value)} /></label>
            <Button type="submit" disabled={!request.trim() || mutations.request.isPending} aria-busy={mutations.request.isPending}>{t(($) => $.memory.request)}</Button>
            {submitted && <p role="status" className="text-body-sm">{t(($) => $.memory.queued)}</p>}
            {mutations.request.isError && <p role="alert" className="text-body-sm text-destructive">{mutations.request.error.message}</p>}
          </form>
          {job && <p className="text-body-sm text-muted-foreground" role="status">{t(($) => $.memory.latest_job)}: {t(($) => $.memory.jobs[job.state])}{job.error && <span className="block text-destructive">{job.error}</span>}</p>}
        </div>
      </DialogContent>
    </Dialog>
  );
}

function MemoryEditor({ projectId, memory }: { projectId: string; memory: ProjectMemory }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const mutations = useProjectMemoryMutations(wsId, projectId);
  const paths = useWorkspacePaths();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(memory);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const pending = mutations.save.isPending || mutations.remove.isPending;
  const error = mutations.save.error || mutations.remove.error;
  const fields = ["title", "summary", "content", "applicability", "keywords"] as const;
  return <Dialog open={open} onOpenChange={(value) => { if (pending) return; setOpen(value); if (value) { setDraft(memory); setConfirmDelete(false); mutations.save.reset(); mutations.remove.reset(); } }}>
    <DialogTrigger render={<Button variant="outline" className="w-full h-auto flex-col items-start whitespace-normal text-left" />}>
      <span className="break-words">{memory.title}</span>
      {memory.summary && <span className="text-caption text-muted-foreground line-clamp-2">{memory.summary}</span>}
      <span className="text-caption text-muted-foreground">{t(($) => $.memory.version, { revision: memory.revision })} · {memory.state === "active" ? t(($) => $.memory.active) : t(($) => $.memory.candidate)}{memory.curated && ` · ${t(($) => $.memory.curated)}`}</span>
    </DialogTrigger>
    <DialogContent className="sm:max-w-2xl max-h-[85dvh] flex flex-col overflow-hidden">
      <DialogHeader><DialogTitle>{t(($) => $.memory.edit)}</DialogTitle></DialogHeader>
      <form className="min-h-0 flex flex-col gap-4" onSubmit={async (e) => { e.preventDefault(); try { await mutations.save.mutateAsync({ id: draft.id, data: { ...draft, expected_revision: draft.revision } }); setOpen(false); } catch { /* Preserve the draft for retry. */ } }}>
        <div className="min-h-0 overflow-y-auto space-y-3">
          {fields.map((field) => <label key={field} className="text-body-sm flex flex-col gap-1">{t(($) => $.memory.fields[field])}
            <Textarea required={field === "title" || field === "content"} rows={field === "content" ? 8 : 2} value={draft[field]} onChange={(e) => setDraft({ ...draft, [field]: e.target.value })} />
          </label>)}
          <label className="flex items-center gap-2 text-body-sm"><input type="checkbox" checked={draft.state === "active"} onChange={(e) => setDraft({ ...draft, state: e.target.checked ? "active" : "candidate" })} />{t(($) => $.memory.include)}</label>
          {draft.sources.length > 0 && <div className="text-body-sm"><p>{t(($) => $.memory.sources)}</p><ul className="list-disc pl-5">{draft.sources.map((source, i) => <li key={i} className="break-all">{source.issue_id ? <AppLink className="underline" href={paths.issueDetail(source.issue_id)}>{source.note || source.issue_id}</AppLink> : source.chat_session_id ? <AppLink className="underline" href={paths.chatSession(source.chat_session_id)}>{source.note || source.chat_session_id}</AppLink> : source.note || source.task_id || source.message_id}</li>)}</ul></div>}
          <p className="text-caption text-muted-foreground">{t(($) => $.memory.edit_hint)}</p>
          {confirmDelete && <p className="text-body-sm text-destructive">{t(($) => $.memory.delete_hint)}</p>}
          {error && <p role="alert" className="text-body-sm text-destructive">{error.message}</p>}
        </div>
        <DialogFooter>
          <Button type="button" variant="destructive" disabled={pending} onClick={async () => { if (!confirmDelete) { setConfirmDelete(true); return; } try { await mutations.remove.mutateAsync({ id: draft.id, revision: draft.revision }); setOpen(false); } catch { /* Render the mutation error. */ } }}>{confirmDelete ? t(($) => $.memory.confirm_delete) : t(($) => $.memory.delete)}</Button>
          <Button type="button" variant="outline" disabled={pending} onClick={() => setOpen(false)}>{t(($) => $.memory.cancel)}</Button>
          <Button type="submit" disabled={pending || !draft.title.trim() || !draft.content.trim()} aria-busy={pending}>{t(($) => $.memory.save)}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>;
}
