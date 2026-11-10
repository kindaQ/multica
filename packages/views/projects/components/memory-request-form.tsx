"use client";

import { useState } from "react";
import { useWorkspaceId } from "@multica/core/hooks";
import { useProjectMemoryMutations } from "@multica/core/projects";
import type { Project } from "@multica/core/types";
import { Button } from "@multica/ui/components/ui/button";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { useT } from "../../i18n";

export function MemoryRequestForm({ projectId, projects, onCancel }: { projectId?: string; projects: Project[]; onCancel: () => void }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const [target, setTarget] = useState(projectId ?? "global");
  const [request, setRequest] = useState("");
  const [submitted, setSubmitted] = useState(false);
  const mutations = useProjectMemoryMutations(wsId, target === "global" ? undefined : target);
  const pending = mutations.request.isPending;
  return <form id="memory-request-form" className="space-y-4 rounded-lg border bg-muted/30 p-4" onSubmit={async (event) => {
    event.preventDefault();
    setSubmitted(false);
    try {
      await mutations.request.mutateAsync(request.trim());
      setRequest("");
      setSubmitted(true);
    } catch { /* Preserve the request so the user can retry. */ }
  }}>
    <label className="flex flex-col gap-2 text-label">{t(($) => $.memory.save_scope)}
      <select value={target} disabled={pending} onChange={(event) => { setTarget(event.target.value); setSubmitted(false); mutations.request.reset(); }} className="h-9 min-w-0 rounded-md border border-input bg-background px-3 text-label focus-visible:outline-2 focus-visible:outline-ring">
        <option value="global">{t(($) => $.memory.global_title)}</option>
        {projectId && !projects.some((project) => project.id === projectId) && <option value={projectId}>{t(($) => $.memory.title)}</option>}
        {projects.map((project) => <option key={project.id} value={project.id}>{project.title}</option>)}
      </select>
    </label>
    <label className="flex flex-col gap-2 text-label">{t(($) => $.memory.fields.content)}
      <Textarea required disabled={pending} className="min-h-56 resize-y bg-background leading-relaxed" rows={9} value={request} maxLength={8000} placeholder={t(($) => $.memory.add_placeholder)} onChange={(event) => { setRequest(event.target.value); setSubmitted(false); }} />
    </label>
    <p className="text-label text-muted-foreground">{target === "global" ? t(($) => $.memory.global_effect) : t(($) => $.memory.save_project_effect)}</p>
    {submitted && <p role="status" className="text-label">{t(($) => $.memory.queued)}</p>}
    {mutations.request.isError && <p role="alert" className="text-label text-destructive">{mutations.request.error.message}</p>}
    <div className="flex flex-wrap justify-end gap-2">
      <Button type="button" variant="outline" disabled={pending} onClick={onCancel}>{t(($) => $.memory.cancel)}</Button>
      <Button type="submit" disabled={!request.trim() || pending} aria-busy={pending}>{t(($) => $.memory.submit)}</Button>
    </div>
  </form>;
}
