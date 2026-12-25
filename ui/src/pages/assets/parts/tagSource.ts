import { useState } from "react";
import { Tag } from "lucide-react";

import { usePortalTags } from "@/api/portal/hooks";
import type { PickSource } from "@/lib/picker";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";

const MOST = 100;

/** The tags of the assets the reader can open, most used first, and a way to type a new one. */
export function useTagSource(create = true): PickSource {
  const [text, setText] = useState("");
  const tags = usePortalTags(useDebounced(text, 200));
  return {
    word: ["tag", "tags"],
    placeholder: create ? "Search tags, or type a new one" : "Search tags",
    items: (tags.data?.tags ?? []).map((t) => ({ id: t.tag, name: t.tag, icon: Tag, detail: plural(t.count, "asset") })),
    total: tags.data?.total,
    loading: tags.isPending,
    failed: tags.isError,
    onRetry: () => void tags.refetch(),
    onSearch: setText,
    ...(create && {
      create: {
        label: "Create the tag",
        make: (name: string) => {
          const tag = name.trim().toLowerCase();
          return tag && tag.length <= MOST ? { id: tag, name: tag, icon: Tag, fresh: "New" } : null;
        },
      },
    }),
  };
}
