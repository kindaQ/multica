import { AdminIssueDetailPage } from "@/features/admin/issue-detail-page";
export default async function Page({params}:{params:Promise<{id:string}>}){const {id}=await params;return <AdminIssueDetailPage id={id}/>}
