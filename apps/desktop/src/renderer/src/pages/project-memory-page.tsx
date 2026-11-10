import { useParams } from "react-router-dom";
import { ProjectMemoryPage } from "@multica/views/projects/components";
import { useT } from "@multica/views/i18n";
import { useDocumentTitle } from "@/hooks/use-document-title";

export function ProjectMemoriesRoute() {
  const { id } = useParams<{ id: string }>();
  const { t } = useT("projects");
  useDocumentTitle(t(($) => $.memory.title));
  if (!id) return null;
  return <ProjectMemoryPage projectId={id} />;
}
