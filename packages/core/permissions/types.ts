import type { MemberRole } from "../types";

/**
 * Inputs to every permission rule. Stays role-typed so we don't have to thread
 * `MemberWithUser` (with PII) into pure logic — only what we actually need.
 *
 * `userId === null` models the logged-out edge case; `role === null` models the
 * "not a workspace member" / "member list still loading" case. Both must
 * gracefully deny without throwing.
 */
export interface PermissionContext {
  userId: string | null;
  role: MemberRole | null;
  /**
   * True when the caller holds an active instance-admin grant.
   *
   * An instance administrator is not a member of any workspace by definition,
   * so `role` is null for them everywhere except inside their own workspaces.
   * That makes `role === null` ambiguous: it means both "not a member" and
   * "an admin looking at someone else's workspace". This flag separates the
   * two. It only relaxes WORKSPACE-scoped grants — a private agent stays
   * owner-only for everyone, administrators included.
   */
  isInstanceAdmin?: boolean;
}

/**
 * Stable enum of *why* a permission was denied (or allowed). Lets UIs pick
 * different copy / disabled states / banner variants without parsing the
 * `message` string. Tests assert on `reason`.
 */
export type DecisionReason =
  | "allowed"
  | "not_authenticated"
  | "not_member"
  | "not_owner_role"
  | "not_admin_role"
  | "not_resource_owner"
  | "last_owner"
  | "private_visibility"
  | "unknown";

export interface Decision {
  allowed: boolean;
  reason: DecisionReason;
  /**
   * Human-readable copy for tooltips / banners. Centralised here so view code
   * doesn't drift. UI may still wrap it for emphasis but should not invent
   * its own copy.
   */
  message: string;
}

/** Builder helpers — keeps rules.ts tight. */
export const ALLOW: Decision = {
  allowed: true,
  reason: "allowed",
  message: "",
};

export function deny(reason: DecisionReason, message: string): Decision {
  return { allowed: false, reason, message };
}
