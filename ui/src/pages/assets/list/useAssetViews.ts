import { ListFilter } from "lucide-react";

import { lookOfView, questionOf, useSaveView, useViewsOfAssets, type ViewRow } from "@/api/portal/hooks/viewList";
import { useNames } from "@/api/portal/hooks/names";
import type { ListView, ListViews } from "@/components/ui/list-views";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import type { Navigate } from "../parts/AssetsFrame";

/** The views of assets as the menu over the list offers them: the reader's own, and those shared with them, by who shares them. */
export function useAssetViews(state: ListState, onNavigate: Navigate, onAsk: () => void): ListViews {
  const { data: every = [] } = useViewsOfAssets();
  const save = useSaveView();
  const names = useNames(every.map((v) => v.owner_email));
  // Which columns are shown is the reader's, not the view's.
  const asView = (v: ViewRow): ListView => ({ id: v.id, name: v.name, look: { ...lookOfView(v), flipped: state.flipped } });
  const owners = [...new Set(every.filter((v) => !v.mine).map((v) => v.owner_email))];
  return {
    ready: [],
    own: every.filter((v) => v.mine).map(asView),
    shared: owners.map((email) => ({ label: `Shared by ${names[email.toLowerCase()] ?? email}`, views: every.filter((v) => !v.mine && v.owner_email === email).map(asView) })),
    onAsk,
    onUpdate: async (id, look) => {
      try {
        const saved = await save.mutateAsync({ id, list: questionOf(look), since: every.find((v) => v.id === id)?.updated_at });
        toast({ text: `View “${saved.name}” saved` });
      } catch (e) {
        toast({ text: `The view could not be saved. ${(e as Error).message}` });
      }
    },
    more: [{ id: "all", label: "All views", hint: "Edit, share or delete views", icon: ListFilter, onSelect: () => onNavigate("/views") }],
  };
}
