export function AdminPageHeader({ title, action }: { title: string; action?: React.ReactNode }) {
  return <div className="mb-5 flex items-center justify-between gap-5 border-b border-white/10 pb-4">
    <h1 className="min-w-0 font-heading text-title-lg font-semibold tracking-tight text-white">{title}</h1>
    {action && <div className="flex shrink-0 items-center gap-1.5">{action}</div>}
  </div>;
}
