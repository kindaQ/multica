import { queryOptions } from "@tanstack/react-query";
import { api } from "../api";

export const workflowKeys = {
  all: (wsId: string) => ["workflows", wsId] as const,
  releases: (wsId: string) => [...workflowKeys.all(wsId), "releases"] as const,
  release: (wsId: string, releaseId: string) =>
    [...workflowKeys.all(wsId), "release", releaseId] as const,
};

export function workflowReleaseListOptions(wsId: string) {
  return queryOptions({
    staleTime: 0,
    refetchInterval: 30_000,
    queryKey: workflowKeys.releases(wsId),
    queryFn: () => api.listWorkflowReleases(),
  });
}

export function workflowReleaseOptions(wsId: string, releaseId: string) {
  return queryOptions({
    staleTime: 0,
    refetchInterval: 30_000,
    queryKey: workflowKeys.release(wsId, releaseId),
    queryFn: () => api.getWorkflowRelease(releaseId),
    enabled: Boolean(releaseId),
  });
}

export function workflowStageResourcesOptions(wsId: string, releaseId: string, stageKey: string) {
  return queryOptions({
    queryKey: [...workflowKeys.release(wsId, releaseId), "stage", stageKey],
    queryFn: () => api.getWorkflowStageResources(releaseId, stageKey),
    staleTime: 0,
    enabled: Boolean(releaseId && stageKey),
  });
}

export function workflowReleaseFileOptions(wsId: string, releaseId: string, path: string) {
  return queryOptions({
    queryKey: [...workflowKeys.release(wsId, releaseId), "file", path],
    queryFn: () => api.getWorkflowReleaseFile(releaseId, path),
    staleTime: Infinity,
    enabled: Boolean(releaseId && path),
  });
}
