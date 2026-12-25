import { lookOfView, type ViewRow } from "@/api/portal/hooks/viewList";
import type { ViewDraft } from "./ViewForm";

const NAMED = 200;

/** A form that starts with nothing. */
export const newDraft = (): ViewDraft => ({ name: "", purpose: "", q: "", filters: {}, sort: { key: "updated", dir: "desc" }, layout: "table" });

/** A form that starts with a view as it is saved. */
export function draftOf(view: ViewRow): ViewDraft {
  const { q, filters, sort } = lookOfView(view);
  return { name: view.name, purpose: view.description, q, filters, sort, layout: view.layout };
}

/** A copy under a name of its own, without the collections that its maker cannot open. */
export function copyOf(view: ViewRow, from: ViewDraft = draftOf(view)): ViewDraft {
  const names = view.list?.names ?? {};
  const open = (from.filters.collection ?? []).filter((id) => names[id]);
  return { ...from, name: `${view.name} (copy)`.slice(-NAMED), filters: { ...from.filters, collection: view.list?.hidden_collections ? open : (from.filters.collection ?? []) } };
}
