import { useMemo } from "react";
import { Tag } from "lucide-react";

import { usePageTags } from "@/api/portal/hooks/projectPages";
import type { PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { TAG_MAX } from "./words";

const fresh = (name: string) => {
  const tag = name.trim().toLowerCase();
  return tag && [...tag].length <= TAG_MAX ? { id: tag, name: tag, icon: Tag, fresh: "New" } : null;
};

/** The tags in use on knowledge pages, and a way to make a new one. */
export function usePageTagSource(): PickSource {
  const { data, isPending, isError, refetch } = usePageTags();
  return useMemo(() => ({
    word: ["tag", "tags"],
    placeholder: "Search tags, or type a new one",
    items: (data ?? []).map((t) => ({ id: t.value, name: t.label ?? t.value, detail: plural(t.count, "page"), icon: Tag })),
    loading: isPending,
    failed: isError,
    onRetry: () => void refetch(),
    create: { label: "Create the tag", make: fresh },
  }), [data, isPending, isError, refetch]);
}
