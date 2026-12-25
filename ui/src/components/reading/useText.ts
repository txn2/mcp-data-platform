import { useQuery } from "@tanstack/react-query";

import { authedFetch } from "@/api/authed";
import { fetchContentText } from "@/lib/contentFetch";

/** The text of a document, read again whenever it is opened to be written in. `key` is the thing and its version. */
export function useText(key: readonly unknown[], url: string, enabled = true) {
  return useQuery({ queryKey: [...key, "text"], queryFn: () => fetchContentText(() => authedFetch(url)), enabled, staleTime: 0 });
}
