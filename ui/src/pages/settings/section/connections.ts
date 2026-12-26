import { Plug } from "lucide-react";

import { apiFetch } from "@/api/admin/client";
import type { ListedConnection } from "@/api/admin/hooks/connectionList";
import type { PickItem, PickSource } from "@/lib/picker";

const itemOf = (c: ListedConnection): PickItem => ({ id: c.name, name: c.name, detail: c.description || c.address, icon: Plug });

/** The connections of one kind, found by the server while somebody types. */
export const connectionsOf = (kind: ListedConnection["kind"], word: string): PickSource => ({
  word: ["connection", "connections"],
  placeholder: `Search ${word} connections`,
  whenEmpty: "Add a connection under Admin > Connections first.",
  search: async (text, signal) => {
    const asked = new URLSearchParams({ q: text, "f.kind": kind, per_page: "50", sort: "name" });
    const { items, total } = await apiFetch<{ items: ListedConnection[]; total: number }>(`/connection-instances/list?${asked}`, { signal });
    return { items: items.map(itemOf), total };
  },
});

/** One that is chosen already, before the list has been read. */
export const knownConnection = (name: string | null | undefined): PickItem[] => (name ? [{ id: name, name, icon: Plug }] : []);
