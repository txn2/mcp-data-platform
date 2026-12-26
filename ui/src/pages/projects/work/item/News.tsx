import { useState } from "react";
import { Info } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import type { WorkChange } from "@/api/portal/hooks/work";
import { Button } from "@/components/ui/button";
import { When } from "@/components/ui/values";
import type { Actor } from "@/lib/discussion";
import { compareOrdinal } from "@/lib/sortByName";
import { useMe } from "../usePeople";
import { changesOf, type Told } from "./story";

const newest = (history: WorkChange[]) => history.reduce((at, c) => (c.at > at ? c.at : at), "");

/** What somebody else changed since the page was opened, so that nothing on it moves without a word. */
export function News({ history = [], told }: { history?: WorkChange[]; told: Omit<Told, "whoIs"> }) {
  const me = useMe();
  const [since, setSince] = useState(() => newest(history));
  const theirs = history.filter((c) => c.at > since && c.actor.toLowerCase() !== me).sort((a, b) => compareOrdinal(b.at, a.at));
  const names = useNames(theirs.flatMap((c) => [c.actor, c.from, c.to]));
  const last = theirs[0];
  if (!last) return <div role="status" />;
  const whoIs = (email: string): Actor => ({ email, name: names[email.toLowerCase()], you: email.toLowerCase() === me });
  const said = changesOf([last], { ...told, whoIs })[0]!.did.map((p) => p.text).join("");
  return (
    <div role="status" className="flex items-center gap-2 rounded-md bg-link-surface px-3 py-1.5">
      <Info aria-hidden className="size-4 shrink-0 text-link" />
      <span className="min-w-0 flex-1 wrap-anywhere"><b className="font-semibold">{names[last.actor.toLowerCase()] || last.actor}</b> {said} <When at={last.at} />{theirs.length > 1 && `, and ${theirs.length - 1} more ${theirs.length === 2 ? "change" : "changes"}`}. The page shows it already.</span>
      <Button type="button" variant="ghost" onClick={() => setSince(newest(history))}>OK</Button>
    </div>
  );
}
