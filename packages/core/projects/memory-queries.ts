import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import type { ProjectMemoryWrite } from "../api/memory-schemas";
import { projectKeys } from "./queries";

const memoryKey = (wsId: string, projectId: string) => [...projectKeys.detail(wsId, projectId), "memories"] as const;
export function projectMemoryCountOptions(wsId: string, projectId: string) {
  return queryOptions({
    queryKey: [...memoryKey(wsId, projectId), "count"],
    queryFn: () => api.countProjectMemories(projectId),
    refetchInterval: 15_000,
  });
}
export function projectMemoriesOptions(wsId: string, projectId: string, search = "", offset = 0) {
  return queryOptions({
    queryKey: [...memoryKey(wsId, projectId), search, offset],
    queryFn: () => api.listProjectMemories(projectId, search, offset),
    refetchInterval: 15_000,
  });
}
export function useProjectMemoryMutations(wsId: string, projectId: string) {
  const qc = useQueryClient();
  const onSuccess = () => Promise.all([
    qc.invalidateQueries({ queryKey: memoryKey(wsId, projectId) }),
    qc.invalidateQueries({ queryKey: projectKeys.list(wsId) }),
  ]);
  const save = useMutation({ mutationFn: ({ id, data }: { id?: string; data: ProjectMemoryWrite }) => api.saveProjectMemory(projectId, data, id), onSuccess });
  const remove = useMutation({ mutationFn: ({ id, revision }: { id: string; revision: number }) => api.deleteProjectMemory(projectId, id, revision), onSuccess });
  const request = useMutation({ mutationFn: (text: string) => api.requestProjectMemory(projectId, text), onSuccess });
  return { save, remove, request };
}
export type { ProjectMemory, ProjectMemoryWrite } from "../api/memory-schemas";
