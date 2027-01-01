import { useMemo } from "react";
import { Tag } from "lucide-react";

import { useTopicTags } from "@/api/portal/hooks/projectTopics";
import type { PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";

const LONGEST = 50;

const fresh = (name: string) => {
  const tag = name.trim().toLowerCase();
  return tag && [...tag].length <= LONGEST ? { id: tag, name: tag, icon: Tag, fresh: "New" } : null;
};

/** The tags the topics of this project have, and a way to enter another. */
export function useTopicTagSource(project: string): PickSource {
  const { data, isPending, isError, refetch } = useTopicTags(project);
  return useMemo(() => ({
    word: ["tag", "tags"],
    placeholder: "Search tags or enter a new one",
    items: (data ?? []).map((t) => ({ id: t.value, name: t.value, detail: plural(t.count, "topic"), icon: Tag })),
    loading: isPending,
    failed: isError,
    onRetry: () => void refetch(),
    create: { label: "Create tag", make: fresh },
  }), [data, isPending, isError, refetch]);
}
