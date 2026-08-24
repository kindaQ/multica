"use client";

import { useEffect, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent, type WheelEvent as ReactWheelEvent } from "react";
import Link from "next/link";
import { ArrowRight, ChevronLeft, ChevronRight, GripHorizontal, Mouse, type LucideIcon } from "lucide-react";
import { cn } from "@multica/ui/lib/utils";

export interface InstanceMetricCard {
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

function clamp(value: number, min: number, max: number) {
  return Math.min(Math.max(value, min), max);
}

function MetricDeckCard({ card, index, selectedIndex, dragOffset, dragging, onSelect }: {
  card: InstanceMetricCard;
  index: number;
  selectedIndex: number;
  dragOffset: number;
  dragging: boolean;
  onSelect: () => void;
}) {
  const offset = index - selectedIndex;
  const distance = Math.abs(offset);
  const selected = offset === 0;
  const Icon = card.icon;
  const x = offset * 72 + dragOffset;
  const y = distance * 4;
  const z = selected ? 78 : 12 - distance * 36;
  const rotation = selected ? -4 : offset < 0 ? 24 : -24;
  const scale = selected ? 1 : Math.max(0.72, 0.93 - distance * 0.04);
  const style: CSSProperties = {
    zIndex: 40 - distance,
    opacity: distance > 5 ? 0 : Math.max(0.3, 1 - distance * 0.12),
    transform: `translate(-50%, -50%) translate3d(${x}px, ${y}px, ${z}px) rotateY(${rotation}deg) scale(${scale})`,
    pointerEvents: distance > 5 ? "none" : "auto",
    background: selected
      ? "linear-gradient(145deg, rgba(116,255,179,.92) 0%, rgba(24,232,121,.74) 42%, rgba(8,169,82,.62) 100%)"
      : "linear-gradient(145deg, rgba(255,255,255,.72) 0%, rgba(235,242,238,.32) 46%, rgba(180,192,186,.18) 100%)",
    borderColor: selected ? "rgba(151,255,196,.76)" : "rgba(255,255,255,.52)",
    boxShadow: selected
      ? "inset 0 1px 0 rgba(255,255,255,.72), inset 0 -1px 0 rgba(2,75,34,.22), 0 0 46px rgba(24,232,121,.34), 0 30px 76px rgba(0,0,0,.66)"
      : "inset 0 1px 0 rgba(255,255,255,.88), inset 0 -1px 0 rgba(255,255,255,.18), 0 26px 68px rgba(0,0,0,.52)",
    backdropFilter: "blur(18px) saturate(135%)",
    WebkitBackdropFilter: "blur(18px) saturate(135%)",
  };

  return <button
    type="button"
    aria-label={`${card.title}，${card.value}`}
    aria-pressed={selected}
    onClick={onSelect}
    style={style}
    className={cn(
      "group absolute left-1/2 top-1/2 flex h-[246px] w-[182px] origin-center select-none flex-col overflow-hidden rounded-[20px] border p-4 text-left text-[#101512] outline-none will-change-transform sm:h-[270px] sm:w-[202px] sm:p-5",
      dragging ? "transition-none" : "transition-[transform,opacity,filter] duration-500 ease-[cubic-bezier(.2,.8,.2,1)]",
      selected ? "saturate-100" : "saturate-[.82] hover:saturate-100",
      "focus-visible:ring-2 focus-visible:ring-[#18e879] focus-visible:ring-offset-2 focus-visible:ring-offset-black",
    )}
  >
    <span className="pointer-events-none absolute inset-[1px] rounded-[18px] border border-white/30 shadow-[inset_0_1px_0_rgba(255,255,255,.52)]" />
    <span className={cn("pointer-events-none absolute inset-x-0 top-0 h-[58%] bg-gradient-to-br from-white/72 via-white/12 to-transparent", selected && "from-white/38 via-white/[0.06]")} />
    <span className={cn("pointer-events-none absolute -left-14 -top-24 h-[190%] w-20 rotate-[24deg] bg-gradient-to-r from-transparent via-white/40 to-transparent blur-[1px] transition-transform duration-700 group-hover:translate-x-6", selected && "via-white/24")} />
    <span className="pointer-events-none absolute -right-14 -top-16 size-36 rounded-full bg-white/38 blur-2xl" />
    <span className="pointer-events-none absolute inset-x-5 bottom-0 h-px bg-gradient-to-r from-transparent via-white/50 to-transparent" />

    <div className="relative flex items-start justify-between gap-3">
      <span className="rounded-full border border-black/10 bg-black/[0.06] px-2 py-1 font-mono text-[9px] font-semibold uppercase tracking-[0.14em]">{card.kind}</span>
      <span className="flex size-8 items-center justify-center rounded-full border border-black/10 bg-white/18"><Icon className="size-4" /></span>
    </div>
    <div className="relative mt-auto">
      <div className="font-mono text-[9px] uppercase tracking-[0.12em] opacity-52">{card.subtitle}</div>
      <div className="mt-1.5 font-heading text-[23px] font-semibold leading-tight tracking-[-0.035em]">{card.title}</div>
      <div className="mt-5 flex items-end justify-between gap-3 border-t border-current/15 pt-3.5">
        <div><div className="font-heading text-[34px] font-semibold leading-none tracking-[-0.045em]">{card.value}</div><div className="mt-1.5 text-[10px] opacity-52">{card.meta}</div></div>
        <span className="max-w-[76px] text-right text-[10px] font-medium leading-tight opacity-62">{card.status}</span>
      </div>
    </div>
  </button>;
}

export function InstanceResourceDeck({ cards }: { cards: InstanceMetricCard[] }) {
  const [selectedId, setSelectedId] = useState(cards[Math.floor((cards.length - 1) / 2)]?.id ?? "");
  const [dragOffset, setDragOffset] = useState(0);
  const [dragging, setDragging] = useState(false);
  const selectedIndex = Math.max(0, cards.findIndex((card) => card.id === selectedId));
  const selectedIndexRef = useRef(selectedIndex);
  const dragOffsetRef = useRef(0);
  const dragRef = useRef({ startX: 0, moved: false });
  const wheelRef = useRef<{ delta: number; timer: ReturnType<typeof setTimeout> | null }>({ delta: 0, timer: null });

  useEffect(() => () => {
    if (wheelRef.current.timer) clearTimeout(wheelRef.current.timer);
  }, []);

  if (cards.length === 0) return null;

  const selected = cards[selectedIndex]!;
  const SelectedIcon = selected.icon;
  selectedIndexRef.current = selectedIndex;
  const setVisualOffset = (value: number) => {
    dragOffsetRef.current = value;
    setDragOffset(value);
  };
  const selectIndex = (index: number) => {
    const bounded = clamp(index, 0, cards.length - 1);
    selectedIndexRef.current = bounded;
    setSelectedId(cards[bounded]!.id);
  };
  const onPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.pointerType === "mouse" && event.button !== 0) return;
    dragRef.current = { startX: event.clientX, moved: false };
    setDragging(true);
    event.currentTarget.setPointerCapture(event.pointerId);
  };
  const onPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!dragging) return;
    let delta = event.clientX - dragRef.current.startX;
    if (Math.abs(delta) > 5) dragRef.current.moved = true;
    if (Math.abs(delta) >= 72) {
      const steps = Math.trunc(Math.abs(delta) / 72);
      selectIndex(selectedIndexRef.current + (delta < 0 ? steps : -steps));
      dragRef.current.startX += (delta < 0 ? -1 : 1) * steps * 72;
      delta = event.clientX - dragRef.current.startX;
    }
    setVisualOffset(clamp(delta * 0.72, -64, 64));
  };
  const onPointerUp = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    const residual = dragOffsetRef.current;
    if (Math.abs(residual) > 28) selectIndex(selectedIndexRef.current + (residual < 0 ? 1 : -1));
    setDragging(false);
    setVisualOffset(0);
  };
  const onWheel = (event: ReactWheelEvent<HTMLDivElement>) => {
    event.preventDefault();
    const delta = Math.abs(event.deltaY) >= Math.abs(event.deltaX) ? event.deltaY : event.deltaX;
    wheelRef.current.delta += delta;
    setVisualOffset(clamp(-wheelRef.current.delta * 0.55, -64, 64));
    if (Math.abs(wheelRef.current.delta) >= 56) {
      const steps = Math.trunc(Math.abs(wheelRef.current.delta) / 56);
      const direction = wheelRef.current.delta > 0 ? 1 : -1;
      selectIndex(selectedIndexRef.current + direction * steps);
      wheelRef.current.delta -= direction * steps * 56;
      setVisualOffset(clamp(-wheelRef.current.delta * 0.55, -64, 64));
    }
    if (wheelRef.current.timer) clearTimeout(wheelRef.current.timer);
    wheelRef.current.timer = setTimeout(() => {
      wheelRef.current.delta = 0;
      setVisualOffset(0);
    }, 120);
  };

  return <section aria-labelledby="instance-metric-deck-title" className="relative overflow-hidden rounded-[24px] border border-white/[0.11] bg-[linear-gradient(145deg,rgba(18,23,21,.92),rgba(6,9,8,.96))] shadow-[inset_0_1px_0_rgba(255,255,255,.05),0_30px_100px_rgba(0,0,0,0.38)] backdrop-blur-2xl">
    <div className="pointer-events-none absolute left-[38%] top-[48%] h-72 w-72 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[#18e879]/[0.075] blur-[80px]" />
    <div className="pointer-events-none absolute left-[58%] top-[54%] h-48 w-72 -translate-x-1/2 -translate-y-1/2 rotate-[-12deg] bg-gradient-to-r from-transparent via-white/[0.055] to-transparent blur-2xl" />
    <div className="relative flex items-center justify-between gap-4 border-b border-white/[0.1] bg-[linear-gradient(105deg,rgba(255,255,255,.075),rgba(255,255,255,.018)_58%,transparent)] px-5 py-4 shadow-[inset_0_1px_0_rgba(255,255,255,.1)] backdrop-blur-xl sm:px-6">
      <div className="flex items-center gap-3"><span className="flex size-8 items-center justify-center rounded-full border border-white/10 bg-white/[0.04] text-[#18e879]"><GripHorizontal className="size-3.5" /></span><div><h2 id="instance-metric-deck-title" className="font-heading text-title-sm font-semibold text-white">实例指标卡组</h2><p className="mt-0.5 text-micro text-white/35">拖动或滚动鼠标，在实例核心指标之间切换</p></div></div>
      <div className="hidden items-center gap-2 font-mono text-[10px] uppercase tracking-[0.14em] text-white/35 sm:flex"><Mouse className="size-3.5" />Drag · Scroll · Snap</div>
    </div>

    <div className="grid min-h-[420px] lg:grid-cols-[220px_minmax(420px,1fr)_270px]">
      <div className="relative z-10 m-3 mr-0 hidden rounded-[18px] border border-white/[0.11] bg-[linear-gradient(145deg,rgba(255,255,255,.075),rgba(255,255,255,.018))] p-4 shadow-[inset_0_1px_0_rgba(255,255,255,.11),0_18px_45px_rgba(0,0,0,.24)] backdrop-blur-xl lg:block">
        <div className="mb-3 flex items-center justify-between px-2 font-mono text-[9px] uppercase tracking-[0.16em] text-white/30"><span>全部指标</span><span>{String(cards.length).padStart(2, "0")}</span></div>
        <div className="space-y-1">{cards.map((card, index) => { const active = index === selectedIndex; return <button key={card.id} type="button" onClick={() => selectIndex(index)} className={cn("group flex w-full items-center gap-3 rounded-xl border px-3 py-2.5 text-left transition-colors", active ? "border-white/[0.1] bg-[linear-gradient(110deg,rgba(255,255,255,.12),rgba(255,255,255,.045))] text-white shadow-[inset_0_1px_0_rgba(255,255,255,.12)]" : "border-transparent text-white/42 hover:border-white/[0.07] hover:bg-white/[0.04] hover:text-white/75")}><span className={cn("size-1.5 shrink-0 rounded-full", active ? "bg-[#18e879] shadow-[0_0_12px_rgba(24,232,121,.9)]" : card.accent)} /><span className="min-w-0 flex-1"><span className="block truncate text-caption font-medium">{card.title}</span><span className="mt-0.5 block truncate font-mono text-[9px] uppercase tracking-[0.08em] opacity-45">{card.kind}</span></span><span className="font-heading text-caption font-semibold text-white/65">{card.value}</span></button>; })}</div>
      </div>

      <div role="group" aria-label="可拖动和滚轮控制的实例指标卡片组" onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={onPointerUp} onWheel={onWheel} className={cn("relative min-w-0 overflow-hidden border-b border-white/[0.08] overscroll-contain lg:border-b-0", dragging ? "cursor-grabbing" : "cursor-grab")} style={{ perspective: "1100px", touchAction: "pan-y" }}>
        <div className="pointer-events-none absolute inset-x-0 bottom-10 mx-auto h-px w-[76%] bg-gradient-to-r from-transparent via-white/15 to-transparent" />
        <div className="pointer-events-none absolute bottom-6 left-1/2 h-16 w-[54%] -translate-x-1/2 rounded-[50%] bg-black/70 blur-xl" />
        {cards.map((card, index) => <MetricDeckCard key={card.id} card={card} index={index} selectedIndex={selectedIndex} dragOffset={dragOffset} dragging={dragging} onSelect={() => { if (!dragRef.current.moved) selectIndex(index); }} />)}
        <div className="absolute bottom-4 left-1/2 z-50 flex -translate-x-1/2 items-center gap-1.5">{cards.map((card, index) => <button key={card.id} type="button" aria-label={`选择${card.title}`} onClick={() => selectIndex(index)} className={cn("h-1 rounded-full transition-all", index === selectedIndex ? "w-6 bg-[#18e879]" : "w-1.5 bg-white/20 hover:bg-white/45")} />)}</div>
        <button type="button" aria-label="上一个指标" disabled={selectedIndex === 0} onClick={() => selectIndex(selectedIndex - 1)} className="absolute left-3 top-1/2 z-50 flex size-8 -translate-y-1/2 items-center justify-center rounded-full border border-white/10 bg-black/45 text-white/60 backdrop-blur transition hover:border-white/25 hover:text-white disabled:opacity-20 sm:left-5"><ChevronLeft className="size-4" /></button>
        <button type="button" aria-label="下一个指标" disabled={selectedIndex === cards.length - 1} onClick={() => selectIndex(selectedIndex + 1)} className="absolute right-3 top-1/2 z-50 flex size-8 -translate-y-1/2 items-center justify-center rounded-full border border-white/10 bg-black/45 text-white/60 backdrop-blur transition hover:border-white/25 hover:text-white disabled:opacity-20 sm:right-5"><ChevronRight className="size-4" /></button>
      </div>

      <aside aria-live="polite" className="relative z-10 m-3 rounded-[18px] border border-white/[0.11] bg-[linear-gradient(145deg,rgba(255,255,255,.075),rgba(255,255,255,.018))] p-5 shadow-[inset_0_1px_0_rgba(255,255,255,.11),0_18px_45px_rgba(0,0,0,.24)] backdrop-blur-xl sm:p-6 lg:ml-0">
        <div className="flex items-center justify-between"><span className="font-mono text-[9px] uppercase tracking-[0.16em] text-white/30">当前指标</span><span className="flex items-center gap-1.5 rounded-full border border-[#18e879]/25 bg-[#18e879]/10 px-2 py-1 text-[10px] font-medium text-[#18e879]"><span className="size-1 rounded-full bg-[#18e879]" />已选中</span></div>
        <div className="mt-5 flex size-10 items-center justify-center rounded-full border border-[#18e879]/30 bg-[#18e879]/10 text-[#18e879]"><SelectedIcon className="size-4.5" /></div>
        <div className="mt-4 font-mono text-[10px] uppercase tracking-[0.12em] text-white/38">{selected.kind} · {selected.subtitle}</div>
        <h3 className="mt-1.5 font-heading text-[22px] font-semibold tracking-[-0.03em] text-white">{selected.title}</h3>
        <div className="mt-4 font-heading text-[42px] font-semibold leading-none tracking-[-0.05em] text-white">{selected.value}</div>
        <div className="mt-5 space-y-3 border-y border-white/[0.08] py-4 text-caption"><div className="flex items-center justify-between gap-3"><span className="text-white/35">当前状态</span><span className="truncate text-right text-white/75">{selected.status}</span></div><div className="flex items-center justify-between gap-3"><span className="text-white/35">关联数据</span><span className="truncate text-right text-white/75">{selected.meta}</span></div></div>
        <Link href={selected.href} className="mt-5 flex items-center justify-between rounded-xl bg-white/[0.06] px-3.5 py-3 text-caption font-medium text-white/75 transition hover:bg-[#18e879] hover:text-[#04150c]">查看{selected.title}<ArrowRight className="size-4" /></Link>
      </aside>
    </div>
  </section>;
}
