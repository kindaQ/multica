export function AdminPageHeader({ title, description, action }: { title: string; description: string; action?: React.ReactNode }) {
  return <div className="mb-7 flex items-start justify-between gap-6"><div><h1 className="font-heading text-display-sm font-semibold tracking-tight">{title}</h1><p className="mt-1 text-body text-muted-foreground">{description}</p></div>{action}</div>;
}
