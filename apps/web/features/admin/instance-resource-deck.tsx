"use client";

import { useEffect, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent, type WheelEvent as ReactWheelEvent } from "react";
import Link from "next/link";
import type { InstanceRecentTask } from "@multica/core/admin";
import { paths } from "@multica/core/paths";
import { Activity, ArrowRight, Bot, ChevronLeft, ChevronRight, Clock3, GripHorizontal, Mouse, Wrench } from "lucide-react";
import { cn } from "@multica/ui/lib/utils";

const ACTIVE_STATUSES = new Set(["queued", "dispatched", "running", "waiting_local_directory"]);
const statusLabel: Record<string, string> = {
  queued: "等待中",
  dispatched: "已分发",
  running: "运行中",
  waiting_local_directory: "等待目录",
  completed: "已完成",
  failed: "失败",
  cancelled: "已取消",
};

function clamp(value: number, min: number, max: number) {
  return Math.min(Math.max(value, min), max);
}

function formatDuration(ms: number, status: string) {
  if (ms <= 0) return ACTIVE_STATUSES.has(status) ? "等待启动" : "—";
  const seconds = Math.floor(ms / 1000);
  if (seconds < 60) return `${Math.max(1, seconds)} 秒`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  return `${hours} 小时 ${minutes % 60} 分`;
}

function taskStatusColor(status: string) {
  if (status === "running") return "bg-[#18e879] shadow-[0_0_10px_rgba(24,232,121,.9)]";
  if (status === "failed") return "bg-red-400";
  if (status === "completed") return "bg-sky-400";
  if (status === "queued" || status === "dispatched" || status === "waiting_local_directory") return "bg-amber-400";
  return "bg-white/35";
}

function TaskDeckCard({ task, index, selectedIndex, dragOffset, dragging, onSelect }: {
  task: InstanceRecentTask;
  index: number;
  selectedIndex: number;
  dragOffset: number;
  dragging: boolean;
  onSelect: () => void;
}) {
  const offset = index - selectedIndex;
  const distance = Math.abs(offset);
  const selected = offset === 0;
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
    aria-label={`${task.issue_key}，${task.issue_title}，${statusLabel[task.status] ?? task.status}`}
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
      <span className="rounded-full border border-black/10 bg-black/[0.06] px-2 py-1 font-mono text-[9px] font-semibold uppercase tracking-[0.12em]">{task.issue_key}</span>
      <span className="flex items-center gap-1.5 rounded-full border border-black/10 bg-white/18 px-2 py-1 text-[9px] font-medium"><span className={cn("size-1.5 rounded-full", taskStatusColor(task.status))} />{statusLabel[task.status] ?? task.status}</span>
    </div>
    <div className="relative mt-auto">
      <div className="truncate font-mono text-[9px] uppercase tracking-[0.12em] opacity-55">{task.workspace_name}</div>
      <div className="mt-1.5 line-clamp-3 font-heading text-[21px] font-semibold leading-[1.08] tracking-[-0.035em] sm:text-[23px]">{task.issue_title || "未命名 Task"}</div>
      <div className="mt-5 grid grid-cols-2 gap-2 border-t border-current/15 pt-3.5 text-[10px]">
        <div><div className="opacity-48">执行 Agent</div><div className="mt-1 truncate font-medium">{task.agent_name || "—"}</div></div>
        <div className="text-right"><div className="opacity-48">运行时长</div><div className="mt-1 font-medium">{formatDuration(task.duration_ms, task.status)}</div></div>
      </div>
    </div>
  </button>;
}

export function InstanceResourceDeck({ tasks }: { tasks: InstanceRecentTask[] }) {
  const [selectedId, setSelectedId] = useState(tasks[0]?.id ?? "");
  const [dragOffset, setDragOffset] = useState(0);
  const [dragging, setDragging] = useState(false);
  const selectedIndex = Math.max(0, tasks.findIndex((task) => task.id === selectedId));
  const selectedIndexRef = useRef(selectedIndex);
  const dragOffsetRef = useRef(0);
  const dragRef = useRef({ startX: 0, moved: false });
  const wheelRef = useRef<{ delta: number; timer: ReturnType<typeof setTimeout> | null }>({ delta: 0, timer: null });

  useEffect(() => () => {
    if (wheelRef.current.timer) clearTimeout(wheelRef.current.timer);
  }, []);

  if (tasks.length === 0) {
    return <section className="flex min-h-[260px] items-center justify-center rounded-[24px] border border-white/[0.11] bg-[linear-gradient(145deg,rgba(255,255,255,.06),rgba(255,255,255,.015))] shadow-[inset_0_1px_0_rgba(255,255,255,.08)] backdrop-blur-xl"><div className="text-center"><Activity className="mx-auto size-5 text-[#18e879]" /><div className="mt-3 text-body font-medium text-white">暂无 Task 执行记录</div><div className="mt-1 text-caption text-white/35">Task 启动后会在这里形成可浏览的卡片组</div></div></section>;
  }

  const selected = tasks[selectedIndex]!;
  selectedIndexRef.current = selectedIndex;
  const setVisualOffset = (value: number) => {
    dragOffsetRef.current = value;
    setDragOffset(value);
  };
  const selectIndex = (index: number) => {
    const bounded = clamp(index, 0, tasks.length - 1);
    selectedIndexRef.current = bounded;
    setSelectedId(tasks[bounded]!.id);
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

  return <section aria-labelledby="instance-task-deck-title" className="relative overflow-hidden rounded-[24px] border border-white/[0.11] bg-[linear-gradient(145deg,rgba(18,23,21,.92),rgba(6,9,8,.96))] shadow-[inset_0_1px_0_rgba(255,255,255,.05),0_30px_100px_rgba(0,0,0,0.38)] backdrop-blur-2xl">
    <div className="pointer-events-none absolute left-[38%] top-[48%] h-72 w-72 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[#18e879]/[0.075] blur-[80px]" />
    <div className="pointer-events-none absolute left-[58%] top-[54%] h-48 w-72 -translate-x-1/2 -translate-y-1/2 rotate-[-12deg] bg-gradient-to-r from-transparent via-white/[0.055] to-transparent blur-2xl" />
    <div className="relative flex items-center justify-between gap-4 border-b border-white/[0.1] bg-[linear-gradient(105deg,rgba(255,255,255,.075),rgba(255,255,255,.018)_58%,transparent)] px-5 py-4 shadow-[inset_0_1px_0_rgba(255,255,255,.1)] backdrop-blur-xl sm:px-6">
      <div className="flex items-center gap-3"><span className="flex size-8 items-center justify-center rounded-full border border-white/10 bg-white/[0.04] text-[#18e879]"><GripHorizontal className="size-3.5" /></span><div><h2 id="instance-task-deck-title" className="font-heading text-title-sm font-semibold text-white">Task 执行卡组</h2><p className="mt-0.5 text-micro text-white/35">拖动或滚动鼠标，在运行中和最近执行的 Task 之间切换</p></div></div>
      <div className="hidden items-center gap-2 font-mono text-[10px] uppercase tracking-[0.14em] text-white/35 sm:flex"><Mouse className="size-3.5" />Drag · Scroll · Snap</div>
    </div>

    <div className="grid min-h-[420px] lg:grid-cols-[220px_minmax(420px,1fr)_270px]">
      <div className="relative z-10 m-3 mr-0 hidden rounded-[18px] border border-white/[0.11] bg-[linear-gradient(145deg,rgba(255,255,255,.075),rgba(255,255,255,.018))] p-4 shadow-[inset_0_1px_0_rgba(255,255,255,.11),0_18px_45px_rgba(0,0,0,.24)] backdrop-blur-xl lg:block">
        <div className="mb-3 flex items-center justify-between px-2 font-mono text-[9px] uppercase tracking-[0.16em] text-white/30"><span>Task 队列</span><span>{String(tasks.length).padStart(2, "0")}</span></div>
        <div className="max-h-[340px] space-y-1 overflow-y-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">{tasks.map((task, index) => { const active = index === selectedIndex; return <button key={task.id} type="button" onClick={() => selectIndex(index)} className={cn("group flex w-full items-center gap-3 rounded-xl border px-3 py-2.5 text-left transition-colors", active ? "border-white/[0.1] bg-[linear-gradient(110deg,rgba(255,255,255,.12),rgba(255,255,255,.045))] text-white shadow-[inset_0_1px_0_rgba(255,255,255,.12)]" : "border-transparent text-white/42 hover:border-white/[0.07] hover:bg-white/[0.04] hover:text-white/75")}><span className={cn("size-1.5 shrink-0 rounded-full", taskStatusColor(task.status))} /><span className="min-w-0 flex-1"><span className="block truncate text-caption font-medium">{task.issue_title || task.issue_key}</span><span className="mt-0.5 block truncate font-mono text-[9px] uppercase tracking-[0.08em] opacity-45">{task.issue_key} · {task.agent_name}</span></span><span className="font-mono text-[9px] opacity-30">{String(index + 1).padStart(2, "0")}</span></button>; })}</div>
      </div>

      <div role="group" aria-label="可拖动和滚轮控制的 Task 卡片组" onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={onPointerUp} onWheel={onWheel} className={cn("relative min-w-0 overflow-hidden border-b border-white/[0.08] overscroll-contain lg:border-b-0", dragging ? "cursor-grabbing" : "cursor-grab")} style={{ perspective: "1100px", touchAction: "pan-y" }}>
        <div className="pointer-events-none absolute inset-x-0 bottom-10 mx-auto h-px w-[76%] bg-gradient-to-r from-transparent via-white/15 to-transparent" />
        <div className="pointer-events-none absolute bottom-6 left-1/2 h-16 w-[54%] -translate-x-1/2 rounded-[50%] bg-black/70 blur-xl" />
        {tasks.map((task, index) => <TaskDeckCard key={task.id} task={task} index={index} selectedIndex={selectedIndex} dragOffset={dragOffset} dragging={dragging} onSelect={() => { if (!dragRef.current.moved) selectIndex(index); }} />)}
        <div className="absolute bottom-4 left-1/2 z-50 flex max-w-[70%] -translate-x-1/2 items-center gap-1.5">{tasks.map((task, index) => <button key={task.id} type="button" aria-label={`选择${task.issue_key}`} onClick={() => selectIndex(index)} className={cn("h-1 rounded-full transition-all", index === selectedIndex ? "w-6 bg-[#18e879]" : "w-1.5 bg-white/20 hover:bg-white/45")} />)}</div>
        <button type="button" aria-label="上一个 Task" disabled={selectedIndex === 0} onClick={() => selectIndex(selectedIndex - 1)} className="absolute left-3 top-1/2 z-50 flex size-8 -translate-y-1/2 items-center justify-center rounded-full border border-white/10 bg-black/45 text-white/60 backdrop-blur transition hover:border-white/25 hover:text-white disabled:opacity-20 sm:left-5"><ChevronLeft className="size-4" /></button>
        <button type="button" aria-label="下一个 Task" disabled={selectedIndex === tasks.length - 1} onClick={() => selectIndex(selectedIndex + 1)} className="absolute right-3 top-1/2 z-50 flex size-8 -translate-y-1/2 items-center justify-center rounded-full border border-white/10 bg-black/45 text-white/60 backdrop-blur transition hover:border-white/25 hover:text-white disabled:opacity-20 sm:right-5"><ChevronRight className="size-4" /></button>
      </div>

      <aside aria-live="polite" className="relative z-10 m-3 rounded-[18px] border border-white/[0.11] bg-[linear-gradient(145deg,rgba(255,255,255,.075),rgba(255,255,255,.018))] p-5 shadow-[inset_0_1px_0_rgba(255,255,255,.11),0_18px_45px_rgba(0,0,0,.24)] backdrop-blur-xl sm:p-6 lg:ml-0">
        <div className="flex items-center justify-between"><span className="font-mono text-[9px] uppercase tracking-[0.16em] text-white/30">当前 Task</span><span className="flex items-center gap-1.5 rounded-full border border-[#18e879]/25 bg-[#18e879]/10 px-2 py-1 text-[10px] font-medium text-[#18e879]"><span className={cn("size-1 rounded-full", taskStatusColor(selected.status))} />{statusLabel[selected.status] ?? selected.status}</span></div>
        <div className="mt-5 flex size-10 items-center justify-center rounded-full border border-[#18e879]/30 bg-[#18e879]/10 text-[#18e879]"><Activity className="size-4.5" /></div>
        <div className="mt-4 font-mono text-[10px] uppercase tracking-[0.12em] text-white/38">{selected.issue_key} · {selected.workspace_name}</div>
        <h3 className="mt-1.5 line-clamp-2 font-heading text-[21px] font-semibold leading-tight tracking-[-0.03em] text-white">{selected.issue_title || "未命名 Task"}</h3>
        <div className="mt-5 space-y-2.5 border-y border-white/[0.08] py-4 text-caption">
          <div className="flex items-center justify-between gap-3"><span className="flex items-center gap-1.5 text-white/35"><Bot className="size-3.5" />Agent</span><span className="truncate text-right text-white/75">{selected.agent_name || "—"}</span></div>
          <div className="flex items-center justify-between gap-3"><span className="flex items-center gap-1.5 text-white/35"><Activity className="size-3.5" />Runtime</span><span className="truncate text-right text-white/75">{selected.runtime_name || "—"}</span></div>
          <div className="flex items-center justify-between gap-3"><span className="flex items-center gap-1.5 text-white/35"><Clock3 className="size-3.5" />运行时长</span><span className="text-white/75">{formatDuration(selected.duration_ms, selected.status)}</span></div>
          <div className="flex items-center justify-between gap-3"><span className="flex items-center gap-1.5 text-white/35"><Wrench className="size-3.5" />工具 / Token</span><span className="text-white/75">{selected.tool_call_count} / {selected.token_count.toLocaleString("zh-CN")}</span></div>
        </div>
        {(selected.error || selected.failure_reason) && <p className="mt-3 line-clamp-2 rounded-lg border border-red-400/15 bg-red-400/[0.06] px-2.5 py-2 text-[10px] leading-relaxed text-red-200/70">{selected.failure_reason || selected.error}</p>}
        <Link href={paths.admin.issueTask(selected.issue_id, selected.id)} className="mt-4 flex items-center justify-between rounded-xl bg-white/[0.06] px-3.5 py-3 text-caption font-medium text-white/75 transition hover:bg-[#18e879] hover:text-[#04150c]">查看 Task 详情<ArrowRight className="size-4" /></Link>
      </aside>
    </div>
  </section>;
}
