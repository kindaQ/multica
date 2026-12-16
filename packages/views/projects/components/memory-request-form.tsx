"use client";

import { useState } from "react";
import { Loader2 } from "@multica/ui/icons";
import { useWorkspaceId } from "@multica/core/hooks";
import { newMemoryWrite, useProjectMemoryMutations } from "@multica/core/projects";
import { createSafeId } from "@multica/core/utils";
import type { Project } from "@multica/core/types";
import { Button } from "@multica/ui/components/ui/button";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { useT } from "../../i18n";

export function MemoryRequestForm({ projectId, projects, onCancel }: { projectId?: string; projects: Project[]; onCancel: () => void }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const [target, setTarget] = useState(projectId ?? "global");
  const [request, setRequest] = useState("");
  const [submitted, setSubmitted] = useState<"direct" | "manager" | null>(null);
  const [key, setKey] = useState(createSafeId);
  const mutations = useProjectMemoryMutations(wsId, target === "global" ? undefined : target);
  const pending = mutations.request.isPending || mutations.save.isPending;
  const submit = async (mode: "direct" | "manager") => {
    if (pending || !request.trim()) return;
    setSubmitted(null);
    mutations.request.reset();
    mutations.save.reset();
    try {
      if (mode === "direct") {
        await mutations.save.mutateAsync({ data: newMemoryWrite(request, key) });
        setKey(createSafeId());
      } else {
        await mutations.request.mutateAsync(request.trim());
      }
      setRequest("");
      setSubmitted(mode);
    } catch { /* Preserve the request so the user can retry. */ }
  };
  return <form id="memory-request-form" className="space-y-4 rounded-lg border bg-muted/30 p-4" onSubmit={(event) => {
    event.preventDefault();
    void submit("direct");
  }}>
    <label className="flex flex-col gap-2 text-label">{t(($) => $.memory.save_scope)}
      <select value={target} disabled={pending} onChange={(event) => { setTarget(event.target.value); setSubmitted(null); mutations.request.reset(); mutations.save.reset(); }} className="h-9 min-w-0 rounded-md border border-input bg-background px-3 text-label focus-visible:outline-2 focus-visible:outline-ring">
        <option value="global">{t(($) => $.memory.global_title)}</option>
        {projectId && !projects.some((project) => project.id === projectId) && <option value={projectId}>{t(($) => $.memory.title)}</option>}
        {projects.map((project) => <option key={project.id} value={project.id}>{project.title}</option>)}
      </select>
    </label>
    <label className="flex flex-col gap-2 text-label">{t(($) => $.memory.fields.content)}
      <Textarea required disabled={pending} className="min-h-56 resize-y bg-background leading-relaxed" rows={9} value={request} maxLength={8000} placeholder={t(($) => $.memory.add_placeholder)} onChange={(event) => { setRequest(event.target.value); setSubmitted(null); }} />
    </label>
    <p className="text-label text-muted-foreground">{target === "global" ? t(($) => $.memory.global_effect) : t(($) => $.memory.save_project_effect)}</p>
    {submitted && <p role="status" className="text-label">{submitted === "direct" ? t(($) => $.memory.added) : t(($) => $.memory.queued)}</p>}
    {(mutations.request.isError || mutations.save.isError) && <p role="alert" className="text-label text-destructive">{mutations.save.error?.message ?? mutations.request.error?.message}</p>}
    <div className="flex flex-wrap justify-end gap-2">
      <Button type="button" variant="outline" disabled={pending} onClick={onCancel}>{t(($) => $.memory.cancel)}</Button>
      <Button type="button" variant="outline" disabled={!request.trim() || pending} aria-busy={mutations.request.isPending} onClick={() => void submit("manager")}>{mutations.request.isPending && <Loader2 className="size-4 animate-spin" aria-hidden="true" />}{t(($) => $.memory.submit)}</Button>
      <Button type="submit" disabled={!request.trim() || pending} aria-busy={mutations.save.isPending}>{mutations.save.isPending && <Loader2 className="size-4 animate-spin" aria-hidden="true" />}{t(($) => $.memory.add_directly)}</Button>
    </div>
  </form>;
}
