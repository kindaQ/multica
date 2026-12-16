import type { TimelineEntry } from "../types/activity";

/**
 * The display name for a timeline entry's author.
 *
 * Member names come from the workspace member directory, and an instance
 * administrator is in none of them — the directory lookup resolves them to
 * "Unknown". The server ships the author's own name alongside the admin flag,
 * so prefer it whenever it is present.
 */
export function resolveActorDisplayName(
  entry: Pick<TimelineEntry, "actor_type" | "actor_id" | "author_display_name">,
  getActorName: (type: string, id: string) => string,
): string {
  if (entry.actor_type === "member" && entry.author_display_name) {
    return entry.author_display_name;
  }
  return getActorName(entry.actor_type, entry.actor_id);
}
