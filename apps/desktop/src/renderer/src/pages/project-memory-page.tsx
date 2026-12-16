import { useEffect } from "react";
import { useParams } from "react-router-dom";
import { ProjectMemoryPage, SharedMemoryPage } from "@multica/views/projects/components";
import { useT } from "@multica/views/i18n";


export function ProjectMemoriesRoute() {
  const { id } = useParams<{ id: string }>();
  const { t } = useT("projects");
  useEffect(() => { document.title = t(($) => $.memory.title); }, [t]);
  if (!id) return null;
  return <ProjectMemoryPage projectId={id} />;
}

export function SharedMemoriesRoute() {
  const { t } = useT("projects");
  useEffect(() => { document.title = t(($) => $.memory.shared_title); }, [t]);
  return <SharedMemoryPage />;
}
