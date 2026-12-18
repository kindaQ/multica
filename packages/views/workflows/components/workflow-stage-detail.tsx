"use client";

import type { ReactNode } from "react";
import type { WorkflowEdge, WorkflowNode, WorkflowRelease } from "@multica/core/workflows";
import { Badge } from "@multica/ui/components/ui/badge";
import { Button } from "@multica/ui/components/ui/button";
import { WorkflowStageResourcesDialog } from "./workflow-stage-resources";
import { useT } from "../../i18n";

function Row({label, children}: {label: string; children: ReactNode}) {
  return <div className="flex flex-col gap-1 py-2"><dt className="text-caption text-muted-foreground">{label}</dt><dd className="flex flex-col gap-1 break-words text-body">{children}</dd></div>;
}

export function WorkflowStageDetail({node, nodes, edges, onSelect, wsId, release}: {
  wsId: string; release: WorkflowRelease;
  node: WorkflowNode; nodes: WorkflowNode[]; edges: WorkflowEdge[]; onSelect: (key: string) => void;
}) {
  const { t } = useT("workflows");
  const titleOf = (key: string) => key === "$done" ? t(($) => $.terminal) : nodes.find(n => n.key === key)?.title ?? key;
  const yesNo = (value: boolean) => value ? t(($) => $.yes) : t(($) => $.no);
  return <div className="flex flex-col">
    <h2 className="text-title font-medium">{titleOf(node.key)}</h2>
    <code className="break-all text-caption text-muted-foreground">{node.key}</code>
    {!node.isTerminal && <WorkflowStageResourcesDialog wsId={wsId} release={release} node={node} />}
    {!node.isTerminal && <dl className="mt-3">
      <Row label={t(($) => $.detail.role)}>{node.role || t(($) => $.detail.none)}</Row>
      <Row label={t(($) => $.detail.kind)}>{node.kind === "agent" ? t(($) => $.detail.agent_kind) : node.kind === "action" ? t(($) => $.detail.action_kind) : node.kind}</Row>
      <Row label={t(($) => $.detail.issue_scope)}>{node.issueScope}</Row>
      <Row label={t(($) => $.detail.skills)}>{node.skills.length ? node.skills.map(skill => <code key={skill} className="break-all text-caption">{skill}</code>) : t(($) => $.detail.none)}</Row>
      {node.actions.length > 0 && <Row label={t(($) => $.detail.actions)}>{node.actions.map(action => <div key={action.name} className="rounded border p-2">
        <span className="font-medium">{action.name}</span>{action.external && <Badge variant="outline" className="ml-2">{t(($) => $.detail.external)}</Badge>}
        <div className="mt-1 break-all font-mono text-caption">{action.script}</div>
        <div className="text-caption">{t(($) => $.detail.capability)}: {action.capability}</div>
      </div>)}</Row>}
      {node.requiredArtifacts.length > 0 && <Row label={t(($) => $.detail.required_artifacts)}>{node.requiredArtifacts.join(", ")}</Row>}
      {node.publishedArtifacts.length > 0 && <Row label={t(($) => $.detail.published_artifacts)}>{node.publishedArtifacts.join(", ")}</Row>}
      {node.approvalOutcomes.length > 0 && <Row label={t(($) => $.detail.approval_outcomes)}>{node.approvalOutcomes.join(", ")}</Row>}
      {Object.keys(node.approvalWhen).length > 0 && <Row label={t(($) => $.detail.approval_when)}>{Object.entries(node.approvalWhen).map(([key, value]) => <code key={key}>{key}={value}</code>)}</Row>}
      <Row label={t(($) => $.detail.notify_start)}>{yesNo(node.notifyStart)}</Row>
      <Row label={t(($) => $.detail.notify)}>{yesNo(node.notify)}<span className="text-caption text-muted-foreground">{t(($) => $.detail.notify_hint)}</span></Row>
      <Row label={t(($) => $.detail.updates)}>{node.updates.length ? node.updates.join(", ") : t(($) => $.detail.none)}</Row>
      <Row label={t(($) => $.detail.max_visits)}>{node.maxVisits || t(($) => $.unlimited)}</Row>
      <Row label={t(($) => $.detail.rework_approval_after)}>{node.reworkApprovalAfter || t(($) => $.detail.none)}</Row>
    </dl>}
    <h3 className="mt-4 text-body font-medium">{t(($) => $.detail.transitions)}</h3>
    <ul className="mt-2 flex flex-col gap-2">
      {edges.filter(edge => edge.from === node.key || edge.to === node.key).map((edge, index) => <li key={index} className="rounded border p-2 text-caption">
        <div className="flex flex-wrap items-center gap-1"><Badge variant="outline">{edge.outcome}</Badge>{edge.isLoop && <span>{t(($) => $.detail.loop)}</span>}</div>
        <div className="mt-1 flex flex-wrap items-center gap-1">
          <Button variant="link" size="xs" className="h-auto whitespace-normal p-0 text-left" onClick={() => onSelect(edge.from)}>{titleOf(edge.from)}</Button>
          <span aria-hidden="true">→</span>
          <Button variant="link" size="xs" className="h-auto whitespace-normal p-0 text-left" onClick={() => onSelect(edge.to)}>{titleOf(edge.to)}</Button>
        </div>
        {edge.conditions.map(condition => <div key={condition} className="mt-1 break-all font-mono text-muted-foreground">{condition}</div>)}
      </li>)}
    </ul>
  </div>;
}
