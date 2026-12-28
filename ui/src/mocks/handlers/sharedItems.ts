import { http, HttpResponse } from "msw";

import type { SharedItem } from "@/api/portal/hooks/sharedItems";
import { mockSharedWithMe } from "../data/assets";
import { mockSharedCollections } from "../data/collections";
import { allFiles, isShared, shareRow } from "../data/fileStore";
import { mockPromptStore } from "../data/promptStore";

// What other people shared with the reader, of every kind (#3661), from the
// shares each section of the mock portal has.

const DAY = 86_400_000;
const isNew = (at: string) => Date.now() - new Date(at).getTime() < 4 * DAY;

const sharedItems = (): SharedItem[] =>
  [
    ...mockSharedWithMe.map((s) => ({ kind: "asset" as const, id: s.asset.id, name: s.asset.name, shared_by: s.shared_by, shared_at: s.shared_at, permission: s.permission })),
    ...mockSharedCollections.map((s) => ({ kind: "collection" as const, id: s.collection.id, name: s.collection.name, shared_by: s.shared_by, shared_at: s.shared_at, permission: s.permission })),
    ...allFiles.filter(isShared).map((r) => {
      const { by, at, may } = shareRow(r).shared!;
      return { kind: "file" as const, id: r.id, name: r.display_name, shared_by: by, shared_at: at, permission: may === "change" ? ("editor" as const) : ("viewer" as const) };
    }),
    ...Object.values(mockPromptStore.prompts).filter((p) => p.shared_by).map((p) => ({ kind: "prompt" as const, id: p.id, name: p.display_name || p.name, shared_by: p.shared_by!, shared_at: p.shared_at!, permission: "viewer" as const })),
  ]
    .map((it) => ({ ...it, permission: it.permission ?? "viewer", new: isNew(it.shared_at) }))
    .sort((a, b) => b.shared_at.localeCompare(a.shared_at));

export const sharedItemsHandlers = [
  http.get("/api/v1/portal/shared-items", ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const kinds = asked.getAll("kind");
    const items = sharedItems().filter((it) => (kinds.length === 0 || kinds.includes(it.kind)) && (asked.get("unopened") !== "true" || it.new));
    return HttpResponse.json({ items: items.slice(0, Number(asked.get("limit") ?? 20)) });
  }),
];
