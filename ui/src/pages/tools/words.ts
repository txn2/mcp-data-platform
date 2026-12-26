import { BookOpen, Info, Pencil, Plus, type LucideIcon } from "lucide-react";

import type { ToolEffect } from "@/api/admin/hooks/enrichmentRules";
import type { ToolRow } from "@/api/admin/hooks/tools";

// What the pages of the tools call things (#3441 to #3444).

export const EFFECTS: Record<ToolEffect, { word: string; help: string; icon: LucideIcon }> = {
  reads: { word: "Read-only", help: "Does not change data.", icon: BookOpen },
  adds: { word: "Adds data", help: "Adds new data. Existing data is not changed or deleted.", icon: Plus },
  changes: { word: "Changes or deletes data", help: "At least one action of this tool changes or deletes data.", icon: Pencil },
  unstated: { word: "Unknown", help: "The tool does not specify whether it changes data. Assistants assume that it can.", icon: Info },
};
export const effectOf = (value: string): (typeof EFFECTS)[ToolEffect] | undefined => (EFFECTS as Partial<typeof EFFECTS>)[value as ToolEffect];

export const STATUS_HELP: Record<string, string> = {
  shown: "Assistants can see this tool",
  hidden: "Assistants cannot see this tool",
  failing: "At least 5 calls and 10% of all calls failed",
  changed: "The description for assistants was changed",
};

type Standing = "Visible" | "Hidden" | "Fails often";
export const standing = ({ hidden, fails_often }: Pick<ToolRow, "hidden" | "fails_often">): Standing => {
  if (hidden) return "Hidden";
  return fails_often ? "Fails often" : "Visible";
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
