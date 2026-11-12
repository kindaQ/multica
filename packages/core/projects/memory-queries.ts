import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import type { ProjectMemoryWrite } from "../api/memory-schemas";
import { projectKeys } from "./queries";

const memoryKey = (wsId: string, projectId?: string) => projectId ? [...projectKeys.detail(wsId, projectId), "memories"] as const : [...projectKeys.all(wsId), "shared-memories"] as const;
export function projectMemoryCountOptions(wsId: string, projectId?: string) {
  return queryOptions({
    queryKey: [...memoryKey(wsId, projectId), "count"],
    queryFn: () => projectId ? api.countProjectMemories(projectId) : api.countSharedMemories(wsId),
    refetchInterval: 15_000,
    staleTime: 0,
    refetchOnMount: "always",
    refetchOnWindowFocus: "always",
  });
}
export function projectMemoriesOptions(wsId: string, projectId?: string, search = "", offset = 0) {
  return queryOptions({
    queryKey: [...memoryKey(wsId, projectId), search, offset],
    queryFn: () => projectId ? api.listProjectMemories(projectId, search, offset) : api.listSharedMemories(wsId, search, offset),
    refetchInterval: 15_000,
    staleTime: 0,
    refetchOnMount: "always",
    refetchOnWindowFocus: "always",
  });
}
export function useProjectMemoryMutations(wsId: string, projectId?: string) {
  const qc = useQueryClient();
  const onSuccess = () => Promise.all([
    qc.invalidateQueries({ queryKey: memoryKey(wsId, projectId) }),
    qc.invalidateQueries({ queryKey: projectKeys.list(wsId) }),
  ]);
  const save = useMutation({ mutationFn: ({ id, data }: { id?: string; data: ProjectMemoryWrite }) => projectId ? api.saveProjectMemory(projectId, data, id) : api.saveSharedMemory(wsId, data, id), onSuccess });
  const remove = useMutation({ mutationFn: ({ id, revision }: { id: string; revision: number }) => projectId ? api.deleteProjectMemory(projectId, id, revision) : api.deleteSharedMemory(wsId, id, revision), onSuccess });
  const request = useMutation({ mutationFn: (text: string) => projectId ? api.requestProjectMemory(projectId, text) : api.requestSharedMemory(wsId, text), onSuccess });
  const retry = useMutation({ mutationFn: (jobId: string) => api.retryMemoryJob(wsId, jobId, projectId), onSuccess });
  return { save, remove, request, retry };
}
export type { ProjectMemory, ProjectMemoryWrite } from "../api/memory-schemas";
