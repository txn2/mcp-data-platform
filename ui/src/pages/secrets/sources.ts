import { IdCard, Plug, Shield } from "lucide-react";

import { usePersonas } from "@/api/admin/hooks";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import { apiFetch } from "@/api/admin/client";
import type { PickItem, PickSource } from "@/lib/picker";
import { plain } from "@/lib/picker";
import { USES } from "./words";

const NAME = /^[a-z0-9][a-z0-9_.-]{0,62}$/;
const own: PickItem[] = Object.entries(USES).map(([id, u]) => ({ id, name: u.label, detail: u.about, group: "The portal itself", icon: Shield }));
const connection = (c: ListedConnection): PickItem => ({ id: c.name, name: c.name, detail: [KINDS[c.kind], c.address].filter(Boolean).join(", "), group: "Connections", icon: Plug });
const KINDS: Record<ListedConnection["kind"], string> = { trino: "Trino", s3: "S3", mcp: "MCP", api: "API", graphql: "GraphQL", appdb: "Application database" };

async function search(text: string, signal: AbortSignal) {
  const asked = new URLSearchParams({ q: text, per_page: "50", sort: "name" });
  const { items, total } = await apiFetch<{ items: ListedConnection[]; total: number }>(`/connection-instances/list?${asked}`, { signal });
  const mine = own.filter((u) => plain(u.name).includes(plain(text)));
  return { items: [...items.map(connection), ...mine], total: total + mine.length };
}

/** Where a secret may be sent: the connections, and what the portal does with one itself. */
export const DESTINATIONS: PickSource = {
  word: ["connection", "connections"],
  placeholder: "Search connections",
  search,
  accept: (text) => (NAME.test(text.trim()) ? { id: text.trim(), name: text.trim(), detail: "No connection has this name yet", icon: Plug, fresh: "New" } : null),
  hint: "You can also type the name of a connection that does not exist yet",
  oneWord: true,
};

/** What is known of the ones that are chosen already. */
export const knownDestinations = (names: string[]): PickItem[] => names.map((id) => own.find((u) => u.id === id) ?? { id, name: id, icon: Plug });

export function usePersonaSource(): PickSource {
  const { data, isError, refetch } = usePersonas();
  return {
    word: ["persona", "personas"],
    placeholder: "Search personas",
    items: data?.personas.map((p) => ({ id: p.name, name: p.display_name, words: p.name, icon: IdCard })),
    loading: !data && !isError,
    failed: isError,
    onRetry: () => void refetch(),
  };
}
