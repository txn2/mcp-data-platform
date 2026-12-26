import { Folder } from "lucide-react";

import { createGroup, usePromptGroups } from "@/api/prompts/collections";
import type { PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";

const NEW = "new:";
const LONGEST = 128;

/** The collection that was chosen. One that was typed is made first. */
export async function settledGroup(id: string): Promise<string> {
  return id.startsWith(NEW) ? (await createGroup({ name: id.slice(NEW.length), description: "" })).id : id;
}

const make = (typed: string) => {
  const name = typed.trim();
  return name && [...name].length <= LONGEST ? { id: `${NEW}${name}`, name, icon: Folder, fresh: "New" } : null;
};

/** The collections of prompts, to choose one. `now` is the one they are all in. */
export function useGroupSource(now?: string): PickSource {
  const { data, isPending, isError, refetch } = usePromptGroups();
  return {
    word: ["collection", "collections"],
    placeholder: "Search collections, or type a new one",
    items: data?.data.map((c) => ({ id: c.id, name: c.name, icon: Folder, detail: c.description || plural(c.prompt_count, "prompt"), reason: c.id === now ? "It is in this collection now" : undefined })),
    loading: isPending,
    failed: isError,
    onRetry: () => void refetch(),
    create: { label: "Create the collection", make },
  };
}
