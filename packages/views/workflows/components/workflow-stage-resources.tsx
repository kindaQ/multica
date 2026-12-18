"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useWorkspacePaths } from "@multica/core/paths";
import { workflowReleaseFileOptions, workflowStageResourcesOptions, type WorkflowNode, type WorkflowRelease } from "@multica/core/workflows";
import { Button } from "@multica/ui/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@multica/ui/components/ui/dialog";
import { useT } from "../../i18n";
import { AppLink } from "../../navigation";
import { FileViewer, isMarkdownPath, type FileMode } from "../../skills/components/file-viewer";

interface Props { wsId: string; release: WorkflowRelease; node: WorkflowNode }

export function WorkflowStageResourcesDialog(props: Props) {
  const { t } = useT("workflows");
  const [open, setOpen] = useState(false);
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger render={<Button variant="outline" size="sm" className="mt-3" />}>
      {t(($) => $.resources.open)}
    </DialogTrigger>
    <DialogContent className="flex h-[85vh] max-h-[900px] flex-col overflow-hidden sm:max-w-5xl">
      <DialogHeader>
        <DialogTitle>{props.node.title} · {props.node.role}</DialogTitle>
        <DialogDescription>{t(($) => $.resources.snapshot, {name: props.release.name, version: props.release.version})}</DialogDescription>
      </DialogHeader>
      {open && <Resources key={`${props.release.id}:${props.node.key}`} {...props} />}
    </DialogContent>
  </Dialog>;
}

function Resources({wsId, release, node}: Props) {
  const { t } = useT("workflows");
  const paths = useWorkspacePaths();
  const resources = useQuery(workflowStageResourcesOptions(wsId, release.id, node.key));
  const [selected, setSelected] = useState("");
  const [mode, setMode] = useState<FileMode>("preview");
  const data = resources.data;
  const filePath = selected || data?.role_file || data?.context_file || data?.skills[0]?.path || "";
  const file = useQuery(workflowReleaseFileOptions(wsId, release.id, filePath));
  const fileButton = (path: string, label: string) => path && <Button key={path} variant={filePath === path ? "secondary" : "ghost"} size="sm" className="h-auto w-full justify-start whitespace-normal break-all py-2 text-left" aria-pressed={filePath === path} onClick={() => setSelected(path)}>{label}</Button>;
  if (resources.isError) return <LoadError retry={() => resources.refetch()} />;
  if (!data) return <p role="status">{t(($) => $.resources.loading)}</p>;
  return <>
    <div className="max-h-28 shrink-0 overflow-y-auto text-caption">
      {node.kind === "action" ? <p>{t(($) => $.resources.action_hint)}</p> : <>
        <h3 className="font-medium">{t(($) => $.resources.agents)}</h3>
        <p className="text-muted-foreground">{t(($) => $.resources.agent_hint)}</p>
        {data.agents.length ? <ul className="mt-1 flex flex-wrap gap-x-4 gap-y-1">{data.agents.filter(a => a.id).map(agent => <li key={`${agent.squad_id}:${agent.id}`}><AppLink className="underline underline-offset-2" href={`${paths.agentDetail(agent.id)}?view=instructions`}>{agent.name} · {agent.squad_name}</AppLink></li>)}</ul> : <p>{t(($) => $.resources.no_agents)}</p>}
      </>}
    </div>
    <div className="grid min-h-0 flex-1 grid-rows-[minmax(0,1fr)_minmax(0,3fr)] overflow-hidden rounded-lg border sm:grid-cols-[240px_minmax(0,1fr)] sm:grid-rows-1">
      <nav aria-label={t(($) => $.resources.files)} className="min-h-0 overflow-y-auto border-b p-2 sm:border-b-0 sm:border-r">
        {fileButton(data.context_file, t(($) => $.context))}
        {fileButton(data.role_file, t(($) => $.role_instructions))}
        {data.skills.map(skill => <details key={skill.path} open className="mt-3">
          <summary className="cursor-pointer break-all px-2 text-body font-medium">{skill.name}</summary>
          {fileButton(skill.path, "SKILL.md")}
          {skill.files.map(path => fileButton(path, path.slice(skill.path.lastIndexOf("/") + 1)))}
          {skill.workspace_skill_id && <AppLink className="m-2 block text-caption underline underline-offset-2" href={paths.skillDetail(skill.workspace_skill_id)}>{t(($) => $.resources.skill_config)}</AppLink>}
        </details>)}
      </nav>
      <div className="flex min-h-0 min-w-0 flex-col">
        {filePath ? <>
          <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b p-3">
            <code className="min-w-0 break-all text-caption">{filePath}</code>
            {isMarkdownPath(filePath) && <Button variant="outline" size="xs" onClick={() => setMode(mode === "preview" ? "raw" : "preview")}>{mode === "preview" ? t(($) => $.resources.source) : t(($) => $.resources.preview)}</Button>}
          </div>
          <div className="min-h-0 flex-1 overflow-auto">
            {file.isError ? <LoadError retry={() => file.refetch()} /> : file.isPending ? <p role="status" className="p-4">{t(($) => $.resources.loading)}</p> : file.data.path !== filePath ? <LoadError retry={() => file.refetch()} /> : file.data.content ? <FileViewer key={filePath} path={filePath} content={file.data.content} mode={mode} readOnly onChange={() => {}} /> : <p className="p-4 text-muted-foreground">{t(($) => $.resources.empty_file)}</p>}
          </div>
        </> : <p className="p-4 text-muted-foreground">{t(($) => $.resources.no_files)}</p>}
      </div>
    </div>
  </>;
}

function LoadError({retry}: {retry: () => unknown}) {
  const { t } = useT("workflows");
  return <div role="alert" className="p-4"><p>{t(($) => $.resources.load_error)}</p><Button variant="outline" size="sm" className="mt-2" onClick={() => retry()}>{t(($) => $.retry)}</Button></div>;
}
