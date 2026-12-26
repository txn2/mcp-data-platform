import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import type { Partly } from "./AddSheet";

/** What could not be added, and why. */
export function NotAll({ partly: { added, not }, onHide }: { partly: Partly; onHide: () => void }) {
  return (
    <Note tone="warn" title={`${added} added, ${not.length} skipped`}>
      <ul>{not.map((n, i) => <li key={i} className="wrap-anywhere">“{n.name.slice(0, 60)}”: {n.reason}</li>)}</ul>
      <Button type="button" variant="link" className="-ml-1 px-1" onClick={onHide}>Dismiss</Button>
    </Note>
  );
}
