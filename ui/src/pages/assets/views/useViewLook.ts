import { lookOfView, type ViewRow } from "@/api/portal/hooks/viewList";
import type { ViewLayout } from "@/api/portal/hooks/views";
import { readTerms, useTermAddress, writeTerms } from "@/components/attributes/termList";
import { EMPTY_LIST, sameLook, toAddress, type ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import type { Navigate } from "../parts/AssetsFrame";
import { allFilters, CONTAINS } from "./viewWords";

// What the reader sees of a view: as it is saved, or as they changed it for
// themselves, which stands in the address.

const CHANGED = "changed";
const BOARD = "board";

export interface ViewLook {
  /** With the words it looks for among them, under CONTAINS. */
  filters: Record<string, string[]>;
  sort: ListState["sort"];
  layout: ViewLayout;
}

const same = (a: ViewLook, b: ViewLook) => a.layout === b.layout && sameLook({ q: "", flipped: [], ...a }, { q: "", flipped: [], ...b });

export function savedLook(view: ViewRow): ViewLook {
  const { q, filters, sort } = lookOfView(view);
  return { filters: allFilters({ q, filters }), sort, layout: view.layout };
}

function fromState({ filters, sort, layout }: ListState, board: string | null): ViewLook {
  const drawn: ViewLayout = layout === "pictures" ? "grid" : "table";
  return { filters, sort, layout: board === "status" || board === "tag" ? `board_${board}` : drawn };
}

/** The question to the list of assets: the view, and what is typed in it. */
export function askOf(look: ViewLook, typed: ListState): ListState {
  const { [CONTAINS]: words = [], ...filters } = look.filters;
  return { ...EMPTY_LIST, q: [...words, typed.q].filter((t) => t.trim()).join(" "), filters, sort: look.sort, page: typed.page };
}

export interface LookOfView {
  look: ViewLook;
  changed: boolean;
  /** What the list page is given. The filters of the view stand over it, not in it. */
  state: ListState;
  onState: (state: ListState) => void;
  onLook: (part: Partial<ViewLook>) => void;
  onDiscard: () => void;
  open: OpenRow;
}

export function useViewLook(view: ViewRow, currentPath: string, onNavigate: Navigate): LookOfView {
  const [asked, , open] = useTermAddress(currentPath, onNavigate);
  const [route = "", search = ""] = readTerms(currentPath).split("?");
  const params = new URLSearchParams(search);
  const saved = savedLook(view);
  const own = params.has(CHANGED) ? fromState(asked, params.get(BOARD)) : saved;
  const changed = !same(own, saved);
  const go = (look: ViewLook, list: Partial<ListState>) => {
    const differs = !same(look, saved);
    const rest = new URLSearchParams(search);
    rest.delete(CHANGED);
    rest.delete(BOARD);
    if (differs) {
      rest.set(CHANGED, "yes");
      if (look.layout.startsWith("board_")) rest.set(BOARD, look.layout.slice("board_".length));
    }
    const kept: Partial<ListState> = differs ? { filters: look.filters, sort: look.sort, layout: look.layout === "grid" ? "pictures" : "rows" } : { filters: {}, sort: null, layout: "rows" };
    onNavigate(writeTerms(route + toAddress({ ...asked, ...list, ...kept }, rest.toString())), { replace: true });
  };
  const state: ListState = { ...asked, filters: {}, sort: own.sort, layout: own.layout === "grid" ? "pictures" : "rows" };
  return {
    look: own,
    changed,
    state,
    onState: ({ q, page, flipped, sort }) => go(sort?.key === own.sort?.key && sort?.dir === own.sort?.dir ? own : { ...own, sort }, { q, page, flipped }),
    onLook: (part) => go({ ...own, ...part }, { page: 1 }),
    onDiscard: () => go(saved, { page: 1 }),
    open,
  };
}
