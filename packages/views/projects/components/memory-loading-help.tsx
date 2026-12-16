"use client";

import { CircleHelp } from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@multica/ui/components/ui/popover";
import { useT } from "../../i18n";

export function MemoryLoadingHelp() {
  const { t } = useT("projects");
  const sections = [
    { title: t(($) => $.memory.loading_help.when_title), content: t(($) => $.memory.loading_help.when) },
    { title: t(($) => $.memory.loading_help.scope_title), content: t(($) => $.memory.loading_help.scope) },
    { title: t(($) => $.memory.loading_help.context_title), content: t(($) => $.memory.loading_help.context) },
    { title: t(($) => $.memory.loading_help.priority_title), content: t(($) => $.memory.loading_help.priority) },
    { title: t(($) => $.memory.loading_help.extraction_title), content: t(($) => $.memory.loading_help.extraction) },
  ];
  return <Popover>
    <PopoverTrigger render={<Button variant="ghost" size="sm" className="shrink-0" aria-label={t(($) => $.memory.loading_help.title)} />}>
      <CircleHelp aria-hidden="true" /><span className="hidden sm:inline">{t(($) => $.memory.loading_help.title)}</span>
    </PopoverTrigger>
    <PopoverContent align="end" sideOffset={8} className="max-h-[min(32rem,calc(100dvh-5rem))] w-[28rem] max-w-[calc(100vw-2rem)] gap-4 overflow-y-auto p-5">
      <PopoverTitle className="text-body font-semibold">{t(($) => $.memory.loading_help.title)}</PopoverTitle>
      {sections.map((section) => <section key={section.title} className="space-y-1">
        <h3 className="text-label font-semibold">{section.title}</h3>
        <p className="text-label leading-relaxed text-muted-foreground">{section.content}</p>
      </section>)}
    </PopoverContent>
  </Popover>;
}
