// @vitest-environment node

import { describe, it, expect } from "vitest";
import { resolveActorDisplayName } from "./actor-display-name";

const getActorName = (type: string, id: string) =>
  type === "member" ? `member:${id}` : `${type}:${id}`;

describe("resolveActorDisplayName", () => {
  it("prefers the server-supplied name for a member", () => {
    expect(
      resolveActorDisplayName(
        {
          actor_type: "member",
          actor_id: "user-1",
          author_display_name: "Ada Lovelace",
        },
        getActorName,
      ),
    ).toBe("Ada Lovelace");
  });

  it("falls back to the directory lookup when no name was supplied", () => {
    expect(
      resolveActorDisplayName(
        { actor_type: "member", actor_id: "user-1" },
        getActorName,
      ),
    ).toBe("member:user-1");
  });

  it("ignores the supplied name for a non-member actor", () => {
    expect(
      resolveActorDisplayName(
        {
          actor_type: "agent",
          actor_id: "agent-1",
          author_display_name: "Ada Lovelace",
        },
        getActorName,
      ),
    ).toBe("agent:agent-1");
  });

  it("ignores an empty supplied name", () => {
    expect(
      resolveActorDisplayName(
        { actor_type: "member", actor_id: "user-1", author_display_name: "" },
        getActorName,
      ),
    ).toBe("member:user-1");
  });
});
