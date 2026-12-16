import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import type { Workspace } from "../types";
import { projectKeys } from "../projects/queries";
import { workspaceKeys } from "./queries";

export function useWorkspaceMemoryMutations(workspace: Workspace) {
  const qc = useQueryClient();
  const toggle = useMutation({
    mutationFn: (enabled: boolean) => api.updateWorkspace(workspace.id, {
      settings: { ...workspace.settings, project_memory_enabled: enabled },
    }),
    onSuccess: (updated) => {
      qc.setQueryData(workspaceKeys.list(), (old: Workspace[] | undefined) =>
        old?.map((item) => item.id === updated.id ? updated : item),
      );
    },
    onSettled: () => qc.invalidateQueries({ queryKey: workspaceKeys.list() }),
  });
  const idleHours = useMutation({
    mutationFn: (hours: number) => api.updateWorkspace(workspace.id, { settings: { ...workspace.settings, memory_idle_hours: hours } }),
    onSuccess: (updated) => qc.setQueryData(workspaceKeys.list(), (old: Workspace[] | undefined) => old?.map((item) => item.id === updated.id ? updated : item)),
    onSettled: () => qc.invalidateQueries({ queryKey: workspaceKeys.list() }),
  });
  const managerRuntime = useMutation({
    mutationFn: (runtimeId: string) => api.updateWorkspace(workspace.id, {
      settings: { ...workspace.settings, memory_manager_runtime_id: runtimeId, project_memory_enabled: true },
    }),
    onSuccess: (updated) => {
      qc.setQueryData(workspaceKeys.list(), (old: Workspace[] | undefined) =>
        old?.map((item) => item.id === updated.id ? updated : item),
      );
    },
    onSettled: () => qc.invalidateQueries({ queryKey: workspaceKeys.list() }),
  });
  const clear = useMutation({
    mutationFn: () => api.clearWorkspaceMemories(workspace.id),
    onSuccess: () => qc.invalidateQueries({ queryKey: projectKeys.all(workspace.id) }),
  });
  return { toggle, idleHours, managerRuntime, clear };
}
