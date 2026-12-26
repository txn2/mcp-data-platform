import { IdCard } from "lucide-react";

import { useResolvedRecipients } from "@/api/admin/hooks/settingSections";
import type { PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { NOBODY } from "./recipients";

/** The personas to choose from, with how many people have each, and their names for a sentence. */
export function usePersonas() {
  const { data, isError, refetch } = useResolvedRecipients(NOBODY);
  const all = data?.persona_options;
  const source: PickSource = {
    word: ["persona", "personas"],
    placeholder: "Search personas",
    loading: !all && !isError,
    failed: isError && !all,
    onRetry: () => void refetch(),
    items: all?.map((p) => ({ id: p.name, name: p.display_name || p.name, words: p.name, icon: IdCard, detail: plural(p.people, "person", "people") })),
  };
  return { source, all, nameOf: (name: string) => all?.find((p) => p.name === name)?.display_name || name };
}
