"use client";

import { useId, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@multica/ui/components/ui/button";
import { Switch } from "@multica/ui/components/ui/switch";
import { AlertDialog, AlertDialogTrigger, AlertDialogContent, AlertDialogHeader, AlertDialogTitle, AlertDialogDescription, AlertDialogFooter, AlertDialogCancel, AlertDialogAction } from "@multica/ui/components/ui/alert-dialog";
import { useWorkspaceMemoryMutations } from "@multica/core/workspace/memory-mutations";
import { runtimeListOptions } from "@multica/core/runtimes/queries";
import { useWorkspaceId } from "@multica/core/hooks";
import type { Workspace } from "@multica/core/types";
import { Sparkles, Trash2 } from "@multica/ui/icons";
import { cn } from "@multica/ui/lib/utils";
import { toast } from "sonner";
import { useT } from "../../i18n";

type ControlProps = { workspace: Workspace; canManage: boolean };

export function MemoryAutoExtractionSwitch({ workspace, canManage }: ControlProps) {
  const { t } = useT("settings");
  const { toggle, idleHours, managerRuntime } = useWorkspaceMemoryMutations(workspace);
  const id = useId();
  const wsId = useWorkspaceId();
  const enabled = workspace.settings.project_memory_enabled === true;
  const runtimeId = typeof workspace.settings.memory_manager_runtime_id === "string" ? workspace.settings.memory_manager_runtime_id : "";
  const { data: runtimes = [] } = useQuery({ ...runtimeListOptions(wsId), enabled: !!wsId });
  const pending = toggle.isPending || idleHours.isPending || managerRuntime.isPending;
  const busy = !canManage || pending;
  const onError = () => toast.error(t(($) => $.workspace.memory.save_failed));
  return <div className={cn("flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 rounded-md border px-3 py-2", enabled ? "border-brand/25 bg-brand/10" : "border-border bg-muted/50")}
    title={enabled ? t(($) => $.workspace.memory.active_description) : t(($) => $.workspace.memory.description)}>
    <Sparkles className={cn("hidden size-4 shrink-0 sm:block", enabled ? "text-brand" : "text-muted-foreground")} aria-hidden="true" />
    <label htmlFor={id} className="min-w-0 truncate text-label font-semibold">{t(($) => $.workspace.memory.enabled)}</label>
    <span aria-live="polite" className={cn("shrink-0 text-label font-medium", enabled ? "text-brand" : "text-muted-foreground")}>{enabled ? t(($) => $.workspace.memory.state_on) : t(($) => $.workspace.memory.state_off)}</span>
    <Switch id={id} className="ml-2 origin-right scale-125 data-checked:bg-brand" checked={enabled} disabled={busy || (!enabled && !runtimeId)}
      aria-busy={pending} aria-label={t(($) => $.workspace.memory.enabled)}
      onCheckedChange={(next) => {
        if (!next && !runtimeId) return;
        toggle.mutate(next, { onError });
      }} />
    <label className="flex shrink-0 items-center gap-1 text-label">
      <span className="hidden lg:inline">{t(($) => $.workspace.memory.runtime_label)}</span>
      <select aria-label={t(($) => $.workspace.memory.runtime_label)} value={runtimeId}
        disabled={busy}
        className="h-7 max-w-32 rounded border border-input bg-background px-1 text-label focus-visible:outline-2 focus-visible:outline-ring"
        onChange={(event) => managerRuntime.mutate(event.target.value, { onError })}>
        <option value="">{t(($) => $.workspace.memory.state_off)}</option>
        {runtimes.map((runtime) => (
          <option key={runtime.id} value={runtime.id}>{runtime.custom_name || runtime.name || runtime.id.slice(0, 8)}</option>
        ))}
      </select>
    </label>
    <label className="flex shrink-0 items-center gap-1 text-label">
      <span className="hidden lg:inline">{t(($) => $.workspace.memory.idle_label)}</span>
      <select aria-label={t(($) => $.workspace.memory.idle_label)} value={Number(workspace.settings.memory_idle_hours) || 3}
        disabled={busy}
        className="h-7 max-w-24 rounded border border-input bg-background px-1 text-label focus-visible:outline-2 focus-visible:outline-ring"
        onChange={(event) => idleHours.mutate(Number(event.target.value), { onError })}>
        {[1,2,3,6,12,24,48].map((hours) => <option key={hours} value={hours}>{t(($) => $.workspace.memory.idle_hours, {count:hours})}</option>)}
      </select>
    </label>
  </div>;
}

export function ClearWorkspaceMemoriesButton({ workspace, canManage }: ControlProps) {
  const { t } = useT("settings");
  const { clear } = useWorkspaceMemoryMutations(workspace);
  const [step, setStep] = useState(0);
  const triggerRef = useRef<HTMLButtonElement>(null);
  return <>
    <AlertDialog open={step === 1} onOpenChange={(open) => { if (open) { clear.reset(); setStep(1); } else if (step === 1) setStep(0); }}>
      <AlertDialogTrigger render={<Button ref={triggerRef} variant="ghost" size="sm" className="text-destructive" disabled={!canManage || clear.isPending} />}>
        <Trash2 />{t(($) => $.workspace.memory.clear)}
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t(($) => $.workspace.memory.confirm_title)}</AlertDialogTitle>
          <AlertDialogDescription>{t(($) => $.workspace.memory.confirm_description, { name: workspace.name })}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{t(($) => $.workspace.memory.cancel)}</AlertDialogCancel>
          <AlertDialogAction onClick={() => setStep(2)}>{t(($) => $.workspace.memory.continue)}</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
    <AlertDialog open={step === 2} onOpenChange={(open) => { if (!open && !clear.isPending) setStep(0); }}>
      <AlertDialogContent finalFocus={triggerRef}>
        <AlertDialogHeader>
          <AlertDialogTitle>{t(($) => $.workspace.memory.final_title)}</AlertDialogTitle>
          <AlertDialogDescription>{t(($) => $.workspace.memory.final_description, { name: workspace.name })}</AlertDialogDescription>
        </AlertDialogHeader>
        {clear.isError && <p role="alert" className="text-label text-destructive">{t(($) => $.workspace.memory.clear_failed)}</p>}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={clear.isPending}>{t(($) => $.workspace.memory.cancel)}</AlertDialogCancel>
          <AlertDialogAction variant="destructive" disabled={clear.isPending} aria-busy={clear.isPending}
            onClick={() => clear.mutate(undefined, { onSuccess: () => { setStep(0); toast.success(t(($) => $.workspace.memory.cleared)); } })}>
            {clear.isPending ? t(($) => $.workspace.memory.clearing) : t(($) => $.workspace.memory.confirm_clear)}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </>;
}
