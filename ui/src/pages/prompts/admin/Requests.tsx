import { usePromptList } from "@/api/prompts/prompts";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { sayCount } from "@/lib/values";
import type { Navigate } from "../parts/words";
import type { useAdminAddress } from "./address";
import { RequestSheet } from "./RequestSheet";
import { useDeciding } from "./useDeciding";

const OLDEST: ListState["sort"] = { key: "asked", dir: "asc" };
const AT_ONCE = 200;

/** The open request, with the ones before and after it in the order of the list. */
export function Requests({ own, state, personaOf, onNavigate }: { own: ReturnType<typeof useAdminAddress>; state: ListState; personaOf: (name: string) => string; onNavigate: Navigate }) {
  const inList = own.show === "requests";
  const asked = inList ? { ...state, sort: state.sort ?? OLDEST, page: 1 } : { ...EMPTY_LIST, sort: OLDEST };
  const { list } = usePromptList({ state: asked, show: "requests", attributes: inList ? own.terms : [], admin: true, perPage: AT_ONCE });
  const at = list.rows.findIndex((r) => r.id === own.opened);
  const go = (to: number) => {
    const next = list.rows[to];
    return next && (() => own.onOpened(next.id, { replace: true }));
  };
  const deciding = useDeciding((id) => {
    const left = list.rows.filter((r) => r.id !== id);
    const next = left[Math.min(Math.max(at, 0), left.length - 1)];
    own.onOpened(next?.id ?? null, { replace: true });
    return next !== undefined;
  });
  const row = list.rows[at];
  if (!row) return null;
  return <RequestSheet key={row.id} row={row} personaOf={personaOf} deciding={deciding} place={`Request ${sayCount(at + 1)} of ${sayCount(list.rows.length)}`} onPrevious={go(at - 1)} onNext={go(at + 1)} onClose={() => own.onOpened(null, { replace: true })} onNavigate={onNavigate} />;
}
