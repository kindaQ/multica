"use client";

import { use } from "react";
import { ProjectMemoryPage } from "@multica/views/projects/components";

export default function ProjectMemoriesRoute({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  return <ProjectMemoryPage projectId={id} />;
}
