export function AdminPageHeader({ title, description, action }: { title: string; description: string; action?: React.ReactNode }) {
  return <div className="mb-5 flex items-center justify-between gap-5 border-b border-white/10 pb-4">
    <div className="min-w-0"><h1 className="font-heading text-title-lg font-semibold tracking-tight text-white">{title}</h1><p className="mt-0.5 max-w-2xl truncate text-caption text-white/45">{description}</p></div>
    {action && <div className="flex shrink-0 items-center gap-1.5">{action}</div>}
  </div>;
}
