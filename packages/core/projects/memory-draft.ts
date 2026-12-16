import type { ProjectMemory, ProjectMemoryWrite } from "../api/memory-schemas";

// Bound derived metadata in UTF-8 bytes, matching the server's field limits.
function excerpt(value: string, limit: number) {
  const encoder = new TextEncoder();
  let result = "";
  let bytes = 0;
  for (const char of value.trim()) {
    bytes += encoder.encode(char).length;
    if (bytes > limit) break;
    result += char;
  }
  return result;
}

export function newMemoryWrite(content: string, key: string): ProjectMemoryWrite {
  const body = content.trim();
  const title = excerpt(body.split(/\r?\n/, 1)[0] ?? body, 180);
  return {
    key, title, content: body, summary: excerpt(body, 1600), keywords: title,
    applicability: "", state: "active", expected_revision: 0,
  };
}

export function memoryDraftWrite(draft: ProjectMemory, original: ProjectMemory): ProjectMemoryWrite {
  const changed = draft.content !== original.content || draft.title !== original.title;
  return {
    key: draft.key, title: draft.title, content: draft.content,
    applicability: draft.applicability, state: draft.state, expected_revision: draft.revision,
    summary: changed ? excerpt(draft.content, 1600) : draft.summary,
    keywords: changed ? excerpt(draft.title, 1000) : draft.keywords,
  };
}
