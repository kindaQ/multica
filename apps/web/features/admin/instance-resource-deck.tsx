"use client";

import { useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import Link from "next/link";
import { ArrowRight, ChevronLeft, ChevronRight, GripHorizontal, type LucideIcon } from "lucide-react";
import { cn } from "@multica/ui/lib/utils";

export interface InstanceResourceCard {
  id: string;
  kind: string;
  title: string;
  subtitle: string;
  value: string;
  status: string;
  meta: string;
  href: string;
  icon: LucideIcon;
  accent: string;
}

function ResourceCard({ card, selected, onSelect }: { card: InstanceResourceCard; selected: boolean; onSelect: () => void }) {
  const Icon = card.icon;
  return <button
    type="button"
    aria-pressed={selected}
    onClick={onSelect}
    className={cn(
      "group relative flex h-[218px] w-[188px] shrink-0 snap-center flex-col justify-between rounded-[22px] p-5 text-left transition-[transform,opacity,box-shadow] duration-300 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-success",
      selected
        ? "bg-success text-[#06110a] shadow-[0_0_42px_rgba(19,236,124,0.32)]"
        : "bg-white text-[#101411] opacity-75 shadow-[0_12px_24px_rgba(0,0,0,0.18)] hover:-translate-y-1 hover:opacity-100",
    )}
  >
    <div className="flex items-start justify-between gap-3">
      <span className={cn("rounded-full px-2 py-1 text-micro font-semibold uppercase tracking-[0.12em]", selected ? "bg-black/10" : "bg-black/5")}>{card.kind}</span>
      <Icon className="size-5" />
    </div>
    <div>
      <div className="text-micro opacity-65">{card.subtitle}</div>
      <div className="mt-1 line-clamp-2 font-heading text-title-lg font-semibold leading-tight">{card.title}</div>
    </div>
    <div className="flex items-end justify-between gap-3 border-t border-current/15 pt-3">
      <div><div className="font-heading text-title-lg font-semibold">{card.value}</div><div className="mt-0.5 text-micro opacity-65">{card.meta}</div></div>
      <span className="text-micro font-medium opacity-75">{card.status}</span>
    </div>
  </button>;
}

export function InstanceResourceDeck({ cards }: { cards: InstanceResourceCard[] }) {
  const [selectedId, setSelectedId] = useState(cards[0]?.id ?? "");
  const scrollRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef({ startX: 0, startScrollLeft: 0, moved: false, active: false });
  const suppressClickRef = useRef(false);
  const selected = cards.find((card) => card.id === selectedId) ?? cards[0];

  if (!selected) return null;

  const SelectedIcon = selected.icon;

  const scrollBy = (amount: number) => scrollRef.current?.scrollBy({ left: amount, behavior: "smooth" });
  const onPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.pointerType === "mouse" && event.button !== 0) return;
    const node = scrollRef.current;
    if (!node) return;
    dragRef.current = { startX: event.clientX, startScrollLeft: node.scrollLeft, moved: false, active: true };
    node.setPointerCapture(event.pointerId);
  };
  const onPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    const node = scrollRef.current;
    if (!drag.active || !node) return;
    const delta = event.clientX - drag.startX;
    if (Math.abs(delta) > 6) drag.moved = true;
    if (drag.moved) node.scrollLeft = drag.startScrollLeft - delta;
  };
  const onPointerUp = (event: ReactPointerEvent<HTMLDivElement>) => {
    const node = scrollRef.current;
    if (node?.hasPointerCapture(event.pointerId)) node.releasePointerCapture(event.pointerId);
    suppressClickRef.current = dragRef.current.moved;
    dragRef.current.active = false;
    if (suppressClickRef.current) window.setTimeout(() => { suppressClickRef.current = false; }, 0);
  };

  return <section aria-labelledby="instance-resource-deck-title" className="overflow-hidden rounded-[28px] border border-white/10 bg-[#101512] shadow-[0_20px_70px_rgba(0,0,0,0.24)]">
    <div className="flex items-start justify-between gap-4 border-b border-white/10 px-5 py-5 sm:px-6">
      <div><div className="mb-1 flex items-center gap-2 text-micro font-semibold uppercase tracking-[0.16em] text-success"><GripHorizontal className="size-3.5" />实例资源</div><h2 id="instance-resource-deck-title" className="font-heading text-title-lg font-semibold text-white">实例系统</h2><p className="mt-1 text-caption text-white/45">拖动卡片查看 Workspace、Agent、Runtime 与执行记录</p></div>
      <div className="hidden items-center gap-2 text-micro text-white/35 sm:flex"><span className="size-1.5 rounded-full bg-success" />当前选中资源为绿色</div>
    </div>
    <div className="grid lg:grid-cols-[220px_minmax(0,1fr)_270px]">
      <div className="border-b border-white/10 p-4 lg:border-b-0 lg:border-r lg:p-5">
        <div className="mb-3 flex items-center justify-between text-micro font-semibold uppercase tracking-[0.12em] text-white/35"><span>资源焦点</span><span>{cards.length.toString().padStart(2, "0")}</span></div>
        <div className="space-y-1.5">{cards.map((card) => { const active = card.id === selected.id; return <button key={card.id} type="button" aria-pressed={active} onClick={() => setSelectedId(card.id)} className={cn("flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left transition-colors", active ? "bg-white/10 text-white" : "text-white/50 hover:bg-white/5 hover:text-white/80")}><span className={cn("size-2 shrink-0 rounded-full", active ? "bg-success shadow-[0_0_10px_rgba(19,236,124,0.85)]" : card.accent)} /><span className="min-w-0 flex-1"><span className="block truncate text-body font-medium">{card.title}</span><span className="block truncate text-micro text-white/35">{card.subtitle}</span></span><ChevronRight className="size-3.5 shrink-0 opacity-50" /></button>; })}</div>
      </div>
      <div className="relative min-w-0 overflow-hidden border-b border-white/10 lg:border-b-0">
        <div className="pointer-events-none absolute inset-y-0 left-0 z-10 w-12 bg-gradient-to-r from-[#101512] to-transparent" />
        <div className="pointer-events-none absolute inset-y-0 right-0 z-10 w-12 bg-gradient-to-l from-[#101512] to-transparent" />
        <div ref={scrollRef} onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={onPointerUp} className="flex min-w-0 cursor-grab gap-4 overflow-x-auto px-8 py-8 active:cursor-grabbing [scrollbar-width:none] [&::-webkit-scrollbar]:hidden" style={{ touchAction: "pan-y" }}>
          {cards.map((card) => <ResourceCard key={card.id} card={card} selected={card.id === selected.id} onSelect={() => { if (!suppressClickRef.current) setSelectedId(card.id); }} />)}
        </div>
        <div className="absolute bottom-4 right-5 z-20 flex items-center gap-2"><button type="button" aria-label="向左查看资源" onClick={() => scrollBy(-220)} className="flex size-8 items-center justify-center rounded-full border border-white/15 bg-black/20 text-white/65 transition-colors hover:bg-white/10 hover:text-white"><ChevronLeft className="size-4" /></button><button type="button" aria-label="向右查看资源" onClick={() => scrollBy(220)} className="flex size-8 items-center justify-center rounded-full border border-white/15 bg-black/20 text-white/65 transition-colors hover:bg-white/10 hover:text-white"><ChevronRight className="size-4" /></button></div>
      </div>
      <aside className="p-5 sm:p-6"><div className="mb-4 flex items-center justify-between"><span className="text-micro font-semibold uppercase tracking-[0.12em] text-white/35">当前资源</span><span className="rounded-full bg-success/15 px-2 py-1 text-micro font-medium text-success">已选中</span></div><div className="flex size-11 items-center justify-center rounded-2xl bg-success text-[#06110a]"><SelectedIcon className="size-5" /></div><h3 className="mt-4 font-heading text-title-lg font-semibold text-white">{selected.title}</h3><p className="mt-1 text-caption leading-relaxed text-white/45">{selected.subtitle} · {selected.status}</p><div className="mt-5 space-y-3 border-t border-white/10 pt-4"><div className="flex items-center justify-between text-caption"><span className="text-white/40">规模</span><span className="font-medium text-white">{selected.value}</span></div><div className="flex items-center justify-between text-caption"><span className="text-white/40">关联数据</span><span className="font-medium text-white">{selected.meta}</span></div></div><Link href={selected.href} className="mt-6 flex items-center justify-between rounded-xl border border-success/50 px-3 py-2.5 text-body font-medium text-success transition-colors hover:bg-success/10">打开资源详情<ArrowRight className="size-4" /></Link></aside>
    </div>
  </section>;
}
