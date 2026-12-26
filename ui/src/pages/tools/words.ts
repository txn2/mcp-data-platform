import { BookOpen, Info, Pencil, Plus, type LucideIcon } from "lucide-react";

import type { ToolEffect } from "@/api/admin/hooks/enrichmentRules";
import type { ToolRow } from "@/api/admin/hooks/tools";

// What the pages of the tools call things (#3441 to #3444).

export const EFFECTS: Record<ToolEffect, { word: string; help: string; icon: LucideIcon }> = {
  reads: { word: "Only reads", help: "It does not change anything.", icon: BookOpen },
  adds: { word: "Adds", help: "It adds something new. It does not change or delete what is there.", icon: Plus },
  changes: { word: "Can change or delete", help: "At least one of its actions changes or deletes something.", icon: Pencil },
  unstated: { word: "Not stated", help: "The tool does not say whether it changes data, so assistants treat it as if it might.", icon: Info },
};
export const effectOf = (value: string): (typeof EFFECTS)[ToolEffect] | undefined => (EFFECTS as Partial<typeof EFFECTS>)[value as ToolEffect];

export const STATUS_HELP: Record<string, string> = {
  shown: "Assistants are told that it exists",
  hidden: "Assistants are not told that it exists",
  failing: "5 or more calls failed, and at least 1 in 10",
  changed: "Someone rewrote what assistants read",
};

type Standing = "Shown" | "Hidden" | "Fails often";
export const standing = ({ hidden, fails_often }: Pick<ToolRow, "hidden" | "fails_often">): Standing => {
  if (hidden) return "Hidden";
  return fails_often ? "Fails often" : "Shown";
};

/** A tool that has no title of its own is called by its name, in words. */
export function titleOf({ name, title }: { name: string; title: string }): string {
  if (title && title !== name) return title;
  const words = name.replace(/^.*__/, "").replace(/_/g, " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export const sayConnection = ({ connection, connection_chosen }: Pick<ToolRow, "connection" | "connection_chosen">): string => {
  if (connection_chosen) return "Chosen with each call";
  return connection || "None";
};

export const sayPersonas = (may: number, all: number): string => {
  if (may === 0) return "None";
  return may === all ? "All" : `${may} of ${all}`;
};

export const FILE_SAYS = "Set in the configuration file";

/** Whether the server has nothing of that name. */
export const isMissing = (error: unknown) => (error as { status?: number } | null)?.status === 404;
