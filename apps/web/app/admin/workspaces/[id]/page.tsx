import { AdminDimensionDetailPage } from "@/features/admin/dimension-detail-page";
export default async function Page({params}:{params:Promise<{id:string}>}){const {id}=await params;return <AdminDimensionDetailPage resource="workspaces" id={id}/>}
