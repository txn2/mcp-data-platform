import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import type { Nouns } from "@/lib/list";
import { sayCount } from "@/lib/values";
import type { Partly } from "../list/partly";
import { nameOrCount, quoted } from "./words";

/** Above the rows, after a change to several that did not reach all of them. */
export function PartlyDone<T extends { id: string; name: string }>({ left, nouns: [one, many], onShow, onHide }: { left: Partly<T>; nouns: Nouns; onShow: (items: T[]) => void; onHide: () => void }) {
  const items = left.reasons.flatMap((r) => r.items);
  return (
    <Note tone={left.none ? "error" : "warn"} title={left.title}>
      <ul>
        {left.reasons.map(({ why, items: of }) => <li key={why}>{of.length === 1 ? quoted(of[0]!.name) : `${nameOrCount(of, one, many)}, such as ${quoted(of[0]!.name)}`}: {why}</li>)}
      </ul>
      <div className="flex flex-wrap gap-3">
        <Button type="button" variant="link" className="px-0" onClick={() => onShow(items)}>{items.length === 1 ? "Show it" : `Show those ${sayCount(items.length)}`}</Button>
        <Button type="button" variant="link" className="px-0" onClick={onHide}>Hide this</Button>
      </div>
    </Note>
  );
}
