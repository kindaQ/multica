"use client";

import { useRef, useState } from "react";
import { Button } from "@multica/ui/components/ui/button";
import { Switch } from "@multica/ui/components/ui/switch";
import { AlertDialog, AlertDialogTrigger, AlertDialogContent, AlertDialogHeader, AlertDialogTitle, AlertDialogDescription, AlertDialogFooter, AlertDialogCancel, AlertDialogAction } from "@multica/ui/components/ui/alert-dialog";
import { useWorkspaceMemoryMutations } from "@multica/core/workspace/memory-mutations";
import type { Workspace } from "@multica/core/types";
import { Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useT } from "../../i18n";

type ControlProps = { workspace: Workspace; canManage: boolean };

export function MemoryAutoExtractionSwitch({ workspace, canManage }: ControlProps) {
  const { t } = useT("settings");
  const { toggle } = useWorkspaceMemoryMutations(workspace);
  return <div className="flex flex-col items-end gap-1">
    <div className="flex items-center gap-3 text-label">
      <span>{t(($) => $.workspace.memory.enabled)}</span>
      <Switch checked={workspace.settings.project_memory_enabled !== false} disabled={!canManage || toggle.isPending}
        aria-label={t(($) => $.workspace.memory.enabled)} onCheckedChange={(enabled) => toggle.mutate(enabled)} />
    </div>
    {toggle.isError && <p role="alert" className="text-caption text-destructive">{t(($) => $.workspace.memory.save_failed)}</p>}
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
