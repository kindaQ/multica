import { AdminIssueTaskDetailPage } from "@/features/admin/issue-task-detail-page";

export default async function Page({ params }: { params: Promise<{ id: string; taskId: string }> }) {
  const { id, taskId } = await params;
  return <AdminIssueTaskDetailPage issueId={id} taskId={taskId} />;
}
