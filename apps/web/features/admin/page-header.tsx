import { ShieldCheck } from "lucide-react";

export function AdminPageHeader({ title, description, action }: { title: string; description: string; action?: React.ReactNode }) {
  return <div className="relative mb-7 flex items-start justify-between gap-6 overflow-hidden rounded-3xl border border-border bg-card px-5 py-5 shadow-sm sm:px-6 sm:py-6">
    <div className="pointer-events-none absolute -right-8 -top-10 size-36 rounded-full bg-brand/10 blur-2xl" />
    <div className="relative min-w-0">
      <div className="mb-2 flex items-center gap-2 text-micro font-semibold uppercase tracking-[0.16em] text-brand"><ShieldCheck className="size-3.5" />实例控制台</div>
      <h1 className="font-heading text-display-sm font-semibold tracking-tight">{title}</h1>
      <p className="mt-1.5 max-w-2xl text-body text-muted-foreground">{description}</p>
    </div>
    {action && <div className="relative shrink-0">{action}</div>}
  </div>;
}
