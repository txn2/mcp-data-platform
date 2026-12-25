import { IdCard } from "lucide-react";

import { usePersonas } from "@/api/admin/hooks";
import type { PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";

interface Listed {
  name: string;
  external?: boolean;
}

/** The personas to choose one from. `reasonOf` says why one cannot be chosen here. */
export function usePersonaSource(reasonOf?: (p: Listed) => string | undefined): PickSource {
  const { data, isError, refetch } = usePersonas();
  return {
    word: ["persona", "personas"],
    placeholder: "Search personas",
    items: data?.personas.map((p) => ({ id: p.name, name: p.display_name, words: p.name, detail: p.external ? "For external people" : plural(p.tool_count, "tool"), icon: IdCard, reason: reasonOf?.(p) })),
    loading: !data && !isError,
    failed: isError,
    onRetry: () => void refetch(),
  };
}
