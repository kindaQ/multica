import { ShieldCheck } from "lucide-react";

export function AdminPageHeader({ title, description, action }: { title: string; description: string; action?: React.ReactNode }) {
  return <div className="mb-5 flex items-center justify-between gap-5 border-b border-white/10 pb-4">
    <div className="min-w-0"><div className="mb-1 flex items-center gap-2 text-micro font-semibold uppercase tracking-[0.16em] text-success"><ShieldCheck className="size-3.5" />实例管理</div><h1 className="font-heading text-title-lg font-semibold tracking-tight text-white">{title}</h1><p className="mt-0.5 max-w-2xl truncate text-caption text-white/45">{description}</p></div>
    {action && <div className="flex shrink-0 items-center gap-1.5">{action}</div>}
  </div>;
}
