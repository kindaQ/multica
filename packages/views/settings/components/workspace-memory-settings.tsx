"use client";

import { useWorkspacePaths } from "@multica/core/paths";
import { AppLink } from "../../navigation";
import { useRef, useState } from "react";
import { Button } from "@multica/ui/components/ui/button";
import { Switch } from "@multica/ui/components/ui/switch";
import { AlertDialog, AlertDialogTrigger, AlertDialogContent, AlertDialogHeader, AlertDialogTitle, AlertDialogDescription, AlertDialogFooter, AlertDialogCancel, AlertDialogAction } from "@multica/ui/components/ui/alert-dialog";
import { useWorkspaceMemoryMutations } from "@multica/core/workspace/memory-mutations";
import type { Workspace } from "@multica/core/types";
import { toast } from "sonner";
import { useT } from "../../i18n";
import { SettingsCard, SettingsRow, SettingsSection } from "./settings-layout";

export function WorkspaceMemorySettings({ workspace, canManage }: { workspace: Workspace; canManage: boolean }) {
  const { t } = useT("settings");
  const paths = useWorkspacePaths();
  const { toggle, clear } = useWorkspaceMemoryMutations(workspace);
  const [step, setStep] = useState(0);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const busy = toggle.isPending || clear.isPending;
  return (
    <SettingsSection title={t(($) => $.workspace.memory.section)}>
      <SettingsCard>
        <SettingsRow label={t(($) => $.workspace.memory.shared_title)}>
          <AppLink className="text-body-sm underline" href={paths.sharedMemories()}>{t(($) => $.workspace.memory.manage_shared)}</AppLink>
        </SettingsRow>
        <SettingsRow label={t(($) => $.workspace.memory.enabled)} description={t(($) => $.workspace.memory.description)}>
          <div className="flex items-center gap-3">
            <Switch checked={workspace.settings.project_memory_enabled !== false} disabled={!canManage || busy}
              aria-label={t(($) => $.workspace.memory.enabled)} onCheckedChange={(enabled) => toggle.mutate(enabled)} />
            <AlertDialog open={step === 1} onOpenChange={(open) => { if (open) { clear.reset(); setStep(1); } else if (step === 1) setStep(0); }}>
              <AlertDialogTrigger render={<Button ref={triggerRef} variant="outline" disabled={!canManage || busy} />}>
                {t(($) => $.workspace.memory.clear)}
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
                {clear.isError && <p role="alert" className="text-body-sm text-destructive">{t(($) => $.workspace.memory.clear_failed)}</p>}
                <AlertDialogFooter>
                  <AlertDialogCancel disabled={clear.isPending}>{t(($) => $.workspace.memory.cancel)}</AlertDialogCancel>
                  <AlertDialogAction variant="destructive" disabled={clear.isPending} aria-busy={clear.isPending}
                    onClick={() => clear.mutate(undefined, { onSuccess: () => { setStep(0); toast.success(t(($) => $.workspace.memory.cleared)); } })}>
                    {clear.isPending ? t(($) => $.workspace.memory.clearing) : t(($) => $.workspace.memory.confirm_clear)}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          </div>
        </SettingsRow>
        {toggle.isError && <p role="alert" className="px-4 pb-3 text-body-sm text-destructive">{t(($) => $.workspace.memory.save_failed)}</p>}
      </SettingsCard>
    </SettingsSection>
  );
}
