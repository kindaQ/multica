import { AdminIssueTaskToolsPage } from "@/features/admin/issue-task-tools-page";

export default async function Page({ params }: { params: Promise<{ id: string; taskId: string }> }) {
  const { id, taskId } = await params;
  return <AdminIssueTaskToolsPage issueId={id} taskId={taskId} />;
}
