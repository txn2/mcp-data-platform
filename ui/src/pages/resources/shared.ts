import { Globe, Users, User } from "lucide-react";
import type { UserProfile } from "@/stores/auth";

export function scopeIcon(scope: string) {
  if (scope === "global") return Globe;
  if (scope === "persona") return Users;
  return User;
}

/**
 * scopeLabel names the library a resource is filed in, from the point of view of
 * the person reading it.
 *
 * The viewer is a parameter because a user library is only "My Resources" to the
 * person it belongs to. The administrator's section lists every library at once,
 * and it named another person's library after the reader -- which the move
 * (#1502) turns from a display quirk into a false report of where a file was
 * just put. A library keyed by address is named by that address; one keyed by a
 * subject identifier is described, because a raw UUID names nobody.
 *
 * A viewer that is absent (nobody signed in yet) leaves a user library
 * undecided, which is the only honest answer without an identity to compare to.
 */
export function scopeLabel(scope: string, scopeId: string, viewer?: UserProfile | null) {
  if (scope === "global") return "Global";
  if (scope === "persona") return scopeId;
  if (viewer && scopeId !== "" && scopeId === viewer.user_id) return "My Resources";
  if (scopeId.includes("@")) return `${scopeId}'s resources`;
  return viewer ? "Another person's resources" : "My Resources";
}

/**
 * savedName is the name a file is saved under when it is downloaded: the name
 * it was given (SKILL.md, Makefile) when one was recorded, otherwise its
 * address (#3026).
 */
export function savedName(r: { filename: string; original_filename?: string }): string {
  return r.original_filename || r.filename;
}

/**
 * listedName is the name a file is listed under: its display name, except
 * that a display name that is only the lowercased address (what a file filed
 * by a link or an agent gets) shows the name the file was given instead.
 */
export function listedName(r: { filename: string; display_name: string; original_filename?: string }): string {
  if (r.original_filename && (r.display_name === "" || r.display_name === r.filename)) return r.original_filename;
  return r.display_name || r.filename;
}

