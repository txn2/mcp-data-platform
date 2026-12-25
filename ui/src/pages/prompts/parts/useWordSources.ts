import { Folder, Tag, type LucideIcon } from "lucide-react";

import { usePromptWords } from "@/api/prompts/prompts";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";

const LONGEST = 100;

const make = (icon: LucideIcon, small: boolean) => (typed: string): PickItem | null => {
  const name = small ? typed.trim().toLowerCase() : typed.trim();
  return name && [...name].length <= LONGEST ? { id: name, name, icon, fresh: "New" } : null;
};

/** The tags and the categories of prompts, and a way to type new ones. */
export function useWordSources(admin: boolean): { tags: PickSource; categories: PickSource } {
  const { data, isPending, isError, refetch } = usePromptWords(admin);
  const from = (used: { value: string; count: number }[] = [], icon: LucideIcon) => ({ items: used.map((u) => ({ id: u.value, name: u.value, icon, detail: plural(u.count, "prompt") })), loading: isPending, failed: isError, onRetry: () => void refetch() });
  return {
    tags: { word: ["tag", "tags"], placeholder: "Search tags, or type a new one", ...from(data?.tags, Tag), create: { label: "Create the tag", make: make(Tag, true) } },
    categories: { word: ["category", "categories"], placeholder: "Search categories, or type a new one", ...from(data?.categories, Folder), create: { label: "Create the category", make: make(Folder, false) } },
  };
}
