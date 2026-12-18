"use client";

import { useEffect, useId, useMemo, useRef, useState } from "react";
import { Bot, Cog, Flag, GitBranch, Minus, Plus, RotateCcw } from "lucide-react";
import { layoutWorkflowGraph, NODE_HEIGHT, NODE_WIDTH, type WorkflowGraph, type WorkflowNode } from "@multica/core/workflows";
import { Button } from "@multica/ui/components/ui/button";
import { cn } from "@multica/ui/lib/utils";
import { useT } from "../../i18n";

export function WorkflowStageNode({node, selected, unreachable, onSelect}: {
  node: WorkflowNode; selected: boolean; unreachable: boolean; onSelect: (key: string) => void;
}) {
  const { t } = useT("workflows");
  const Icon = node.isTerminal ? Flag : node.kind === "action" ? Cog : Bot;
  const title = node.isTerminal ? t(($) => $.terminal) : node.title;
  return (
    <button type="button" onClick={() => onSelect(node.key)} aria-pressed={selected} title={title}
      className={cn("flex h-full w-full flex-col gap-2 rounded-lg border bg-card p-3 text-left shadow-xs hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        selected ? "border-primary ring-2 ring-primary bg-accent" : "border-border", unreachable && "border-dashed opacity-60")}>
      <span className="flex w-full items-start gap-2">
        <Icon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
        <span className="line-clamp-2 break-words text-body font-medium">{title}</span>
      </span>
      <span className="mt-auto flex w-full items-center gap-2 text-caption text-muted-foreground">
        <span className="truncate">{node.role}</span>
        {node.isEntry && <span className="text-primary">{t(($) => $.entry)}</span>}
        {node.hasLoop && <GitBranch aria-label={t(($) => $.detail.loop)} className="size-3.5 shrink-0" />}
        {unreachable && <span>{t(($) => $.unreachable)}</span>}
      </span>
    </button>
  );
}

export function WorkflowStageGraph({graph, selectedKey, onSelect}: {
  graph: WorkflowGraph; selectedKey: string | null; onSelect: (key: string) => void;
}) {
  const { t } = useT("workflows");
  const layout = useMemo(() => layoutWorkflowGraph(graph), [graph]);
  const nodes = new Map(graph.nodes.map(node => [node.key, node]));
  const [zoom, setZoom] = useState(1);
  const viewport = useRef<HTMLDivElement>(null);
  const pan = useRef<{x: number; y: number; left: number; top: number} | null>(null);
  const markerId = useId().replaceAll(":", "");
  useEffect(() => {
    const element = viewport.current;
    const position = layout.nodes.find(node => node.key === selectedKey);
    if (!element || !position) return;
    const x = position.x * zoom;
    const y = position.y * zoom;
    if (x < element.scrollLeft || x + NODE_WIDTH * zoom > element.scrollLeft + element.clientWidth) {
      element.scrollLeft = Math.max(0, x - (element.clientWidth - NODE_WIDTH * zoom) / 2);
    }
    if (y < element.scrollTop || y + NODE_HEIGHT * zoom > element.scrollTop + element.clientHeight) {
      element.scrollTop = Math.max(0, y - (element.clientHeight - NODE_HEIGHT * zoom) / 2);
    }
  }, [layout, selectedKey, zoom]);
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" size="icon-sm" aria-label={t(($) => $.zoom_out)} onClick={() => setZoom(v => Math.max(0.1, v - 0.1))} disabled={zoom <= 0.1}><Minus /></Button>
        <span className="w-12 text-center text-caption tabular-nums">{Math.round(zoom * 100)}%</span>
        <Button variant="outline" size="icon-sm" aria-label={t(($) => $.zoom_in)} onClick={() => setZoom(v => Math.min(2, v + 0.1))} disabled={zoom >= 2}><Plus /></Button>
        <Button variant="outline" size="sm" onClick={() => {
          setZoom(Math.max(0.2, Math.min(1, (viewport.current?.clientWidth ?? layout.width) / layout.width)));
          if (viewport.current) { viewport.current.scrollTop = 0; viewport.current.scrollLeft = 0; }
        }}><RotateCcw />{t(($) => $.fit_width)}</Button>
        <Button variant="outline" size="sm" onClick={() => {
          const element = viewport.current;
          if (element) {
            setZoom(Math.max(0.1, Math.min(1, element.clientWidth / layout.width, element.clientHeight / layout.height)));
            element.scrollLeft = 0; element.scrollTop = 0;
          }
        }}>{t(($) => $.fit_graph)}</Button>
        <span className="text-caption text-muted-foreground">{t(($) => $.graph_hint)}</span>
      </div>
      <div ref={viewport} className="h-[65vh] min-h-96 select-none overflow-auto rounded-lg border bg-muted/20" tabIndex={0} role="region" aria-label={t(($) => $.graph)}
        onPointerDown={event => {
          if (event.button !== 0 || (event.target as Element).closest("button")) return;
          const el = event.currentTarget;
          pan.current = {x: event.clientX, y: event.clientY, left: el.scrollLeft, top: el.scrollTop};
          el.setPointerCapture(event.pointerId);
        }}
        onPointerMove={event => {
          if (!pan.current) return;
          event.currentTarget.scrollLeft = pan.current.left - event.clientX + pan.current.x;
          event.currentTarget.scrollTop = pan.current.top - event.clientY + pan.current.y;
        }}
        onPointerUp={event => { pan.current = null; if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId); }}
        onPointerCancel={() => { pan.current = null; }}>
        <div style={{width: layout.width * zoom, height: layout.height * zoom}}>
          <div className="relative origin-top-left" style={{width: layout.width, height: layout.height, transform: `scale(${zoom})`}}>
            <svg width={layout.width} height={layout.height} className="pointer-events-none absolute inset-0" aria-hidden="true">
              <defs><marker id={markerId} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M 0 0 L 10 5 L 0 10 z" fill="context-stroke" /></marker></defs>
              {layout.edges.map(({edge, path}, index) => {
                const selected = edge.from === selectedKey || edge.to === selectedKey;
                return <path key={index} d={path} fill="none" markerEnd={`url(#${markerId})`} strokeWidth={selected ? 2 : 1.5}
                  strokeDasharray={edge.isLoop ? "6 4" : undefined}
                  className={selected ? "stroke-primary" : "stroke-muted-foreground/35"} />;
              })}
            </svg>
            {layout.nodes.map(position => <div key={position.key} className="absolute" style={{left: position.x, top: position.y, width: NODE_WIDTH, height: NODE_HEIGHT}}>
              <WorkflowStageNode node={nodes.get(position.key)!} selected={selectedKey === position.key} unreachable={graph.unreachable.includes(position.key)} onSelect={onSelect} />
            </div>)}
            {layout.edges.map(({edge, alternatives, labelX, labelY}, index) => (edge.from === selectedKey || edge.to === selectedKey) && <div key={index}
              className="pointer-events-none absolute z-10 max-w-64 -translate-x-1/2 -translate-y-1/2 rounded border bg-background px-2 py-1 text-caption shadow-xs"
              style={{left: labelX, top: labelY}}>
              {edge.isLoop && <div className="font-medium">{t(($) => $.detail.loop)}</div>}
              {alternatives.map((alternative, alternativeIndex) => <div key={alternativeIndex} className={alternativeIndex ? "mt-1 border-t pt-1" : undefined}>
                <span className="font-medium">{alternative.outcome}</span>
                {alternative.conditions.map(condition => <div key={condition} className="whitespace-nowrap font-mono text-muted-foreground">{condition}</div>)}
              </div>)}
            </div>)}
          </div>
        </div>
      </div>
    </div>
  );
}
