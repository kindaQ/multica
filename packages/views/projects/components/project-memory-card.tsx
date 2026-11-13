"use client";

import { useId, useState } from "react";
import { Loader2 } from "lucide-react";
import { useWorkspaceId } from "@multica/core/hooks";
import { useProjectMemoryMutations, memoryDraftWrite, type ProjectMemory } from "@multica/core/projects";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { Markdown } from "@multica/ui/markdown";
import { useT } from "../../i18n";

export function MemoryCard({ projectId, memory, scopeLabel, jobs = [], onRefineQueued }: { projectId?: string; memory: ProjectMemory; scopeLabel?: string; jobs?: { id: string; state: string }[]; onRefineQueued?: () => void }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const mutations = useProjectMemoryMutations(wsId, projectId);
  const headingId = useId();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(memory);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [refineJobId, setRefineJobId] = useState<string | null>(null);
  const refineJob = jobs.find((job) => job.id === refineJobId);
  const refining = !!refineJobId && (!refineJob || ["pending", "running", "submitted", "waiting_idle"].includes(refineJob.state));
  const pending = mutations.save.isPending || mutations.remove.isPending || mutations.request.isPending;
  const editError = mutations.save.error || mutations.remove.error;
  const reset = () => { setDraft(memory); setConfirmDelete(false); mutations.save.reset(); mutations.remove.reset(); };
  const supplemental = memory.applicability || memory.sources.length > 0;
  return (
    <article aria-labelledby={headingId} className="min-w-0 space-y-4 rounded-lg border border-border p-5">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <h3 id={headingId} className="break-words text-body font-semibold">{memory.title}</h3>
          <p className="flex flex-wrap items-center gap-2 text-caption text-muted-foreground">{scopeLabel && <span className="rounded bg-muted px-2 py-0.5">{scopeLabel}</span>}<span>{t(($) => $.memory.version, { revision: memory.revision })} · {memory.state === "active" ? t(($) => $.memory.active) : t(($) => $.memory.candidate)}{memory.curated && ` · ${t(($) => $.memory.curated)}`}</span></p>
        </div>
        {!editing && <div className="flex shrink-0 flex-wrap justify-end gap-2">
          <Button variant="outline" size="sm" disabled={pending || refining} aria-busy={mutations.request.isPending} onClick={async () => {
            mutations.request.reset();
            try {
              const job = await mutations.request.mutateAsync(t(($) => $.memory.refine_request, { title: memory.title, id: memory.id }));
              setRefineJobId(job.id);
              onRefineQueued?.();
            } catch { /* Keep the action available for retry. */ }
          }}>{mutations.request.isPending && <Loader2 className="size-4 animate-spin" aria-hidden="true" />}{t(($) => $.memory.refine)}</Button>
          <Button variant="outline" size="sm" disabled={pending} onClick={() => { reset(); setEditing(true); }}>{t(($) => $.memory.edit)}</Button>
        </div>}
      </div>
      {!editing && refineJobId && <p role="status" className="text-body-sm text-muted-foreground">{refining ? t(($) => $.memory.refine_queued) : refineJob?.state === "completed" ? t(($) => $.memory.refine_done) : t(($) => $.memory.jobs[refineJob?.state === "cancelled" ? "cancelled" : "failed"])}</p>}
      {!editing && mutations.request.error && <p role="alert" className="text-body-sm text-destructive">{mutations.request.error.message}</p>}
      {!projectId && editing && <p className="text-body-sm text-muted-foreground">{t(($) => $.memory.shared_effect)}</p>}
      {editing ? (
        <form className="space-y-4" onSubmit={async (e) => {
          e.preventDefault();
          try {
            await mutations.save.mutateAsync({ id: draft.id, data: memoryDraftWrite(draft, memory) });
            setEditing(false);
          } catch { /* Preserve the draft for retry. */ }
        }}>
          <label className="flex flex-col gap-2 text-body-sm">{t(($) => $.memory.fields.title)}<Input required value={draft.title} onChange={(e) => setDraft({ ...draft, title: e.target.value })} /></label>
          <label className="flex flex-col gap-2 text-body-sm">{t(($) => $.memory.fields.content)}<Textarea required className="min-h-72 resize-y leading-relaxed" rows={14} value={draft.content} onChange={(e) => setDraft({ ...draft, content: e.target.value })} /></label>
          <label className="flex items-center gap-2 text-body-sm"><input type="checkbox" checked={draft.state === "active"} onChange={(e) => setDraft({ ...draft, state: e.target.checked ? "active" : "candidate" })} />{t(($) => $.memory.include)}</label>
          <details className="text-body-sm">
            <summary className="cursor-pointer text-muted-foreground">{t(($) => $.memory.details)}</summary>
            <label className="mt-3 flex flex-col gap-2">{t(($) => $.memory.fields.applicability)}<Textarea rows={3} value={draft.applicability} onChange={(e) => setDraft({ ...draft, applicability: e.target.value })} /></label>
            <MemorySources memory={memory} />
          </details>
          <p className="text-caption text-muted-foreground">{t(($) => $.memory.edit_hint)}</p>
          {confirmDelete && <p className="text-body-sm text-destructive">{t(($) => $.memory.delete_hint)}</p>}
          {editError && <p role="alert" className="text-body-sm text-destructive">{editError.message}</p>}
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="destructive" disabled={pending} onClick={async () => {
              if (!confirmDelete) { setConfirmDelete(true); return; }
              try { await mutations.remove.mutateAsync({ id: draft.id, revision: draft.revision }); setEditing(false); } catch { /* Render the mutation error. */ }
            }}>{confirmDelete ? t(($) => $.memory.confirm_delete) : t(($) => $.memory.delete)}</Button>
            <div className="flex flex-1 justify-end gap-2">
              <Button type="button" variant="outline" disabled={pending} onClick={() => { reset(); setEditing(false); }}>{t(($) => $.memory.cancel)}</Button>
              <Button type="submit" disabled={pending || !draft.title.trim() || !draft.content.trim()} aria-busy={pending}>{t(($) => $.memory.save)}</Button>
            </div>
          </div>
        </form>
      ) : (
        <>
          <Markdown className="min-w-0 break-words text-body leading-relaxed" mode="full">{memory.content}</Markdown>
          {supplemental && <details className="text-body-sm">
            <summary className="cursor-pointer text-muted-foreground">{t(($) => $.memory.details)}</summary>
            {memory.applicability && <div className="mt-3 space-y-1"><p className="font-medium">{t(($) => $.memory.fields.applicability)}</p><p className="whitespace-pre-wrap break-words text-muted-foreground">{memory.applicability}</p></div>}
            <MemorySources memory={memory} />
          </details>}
        </>
      )}
    </article>
  );
}

function MemorySources({ memory }: { memory: ProjectMemory }) {
  const { t } = useT("projects");
  if (!memory.sources.length) return null;
  return <div className="mt-3 space-y-1"><p className="font-medium">{t(($) => $.memory.sources)}</p><ul className="list-disc space-y-1 pl-5 text-muted-foreground">{memory.sources.map((source, index) => <li key={index} className="break-words">{source.note || source.issue_id || source.chat_session_id || source.task_id || source.message_id}</li>)}</ul></div>;
}
