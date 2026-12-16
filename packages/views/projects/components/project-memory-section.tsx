"use client";

import { useQuery } from "@tanstack/react-query";
import { useWorkspaceId } from "@multica/core/hooks";
import { useWorkspacePaths } from "@multica/core/paths";
import { projectMemoryCountOptions } from "@multica/core/projects";
import { AppLink } from "../../navigation";
import { useT } from "../../i18n";

export function ProjectMemorySection({ projectId, projectTitle, preview }: { projectId: string; projectTitle?: string; preview?: string }) {
  const { t } = useT("projects");
  const wsId = useWorkspaceId();
  const paths = useWorkspacePaths();
  const memoryCount = useQuery({ ...projectMemoryCountOptions(wsId, projectId), enabled: preview === undefined });
  const href = paths.projectMemories(projectId);
  if (preview !== undefined) {
    return <AppLink href={href} newTabTitle={t(($) => $.memory.title)} aria-label={t(($) => $.memory.open_project, { project: projectTitle ?? "" })} className="block w-full min-w-0 truncate rounded-md py-2 text-body-sm text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring">
      {preview || t(($) => $.memory.none)}
    </AppLink>;
  }
  return <AppLink href={href} newTabTitle={t(($) => $.memory.title)} className="flex w-full flex-col items-start gap-2 rounded-md px-3 py-2 text-body-sm hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring">
    <span className="font-medium">{t(($) => $.memory.title)}</span>
    <span className="text-caption text-muted-foreground" aria-live="polite">
      {memoryCount.data ? t(($) => $.memory.count, { count: memoryCount.data.count }) : memoryCount.isError ? t(($) => $.memory.count_failed) : t(($) => $.memory.loading)}
    </span>
  </AppLink>;
}
