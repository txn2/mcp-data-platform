import { useState } from "react";

import { findCandidates, partKey, useParts, type Candidate } from "@/api/applications/parts";
import type { BulkResult } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural } from "@/lib/values";
import { KIND_ICON } from "../moves/Changes";
import { neverReleased, type AppPage } from "../page/asks";
import { sentence, siteName } from "../words";
import { Buttons, refusal } from "../work/buttons";
import { GROUP } from "./partRows";

function whyNot({ application, missing_environment }: Candidate, mine: boolean): string | undefined {
  if (mine) return "Already a part of this application";
  if (application) return `Used by the application ${application}`;
  return missing_environment ? `The application has no environment called ${missing_environment}. Add that environment first` : undefined;
}

const itemOf = (c: Candidate, mine: ReadonlySet<string>): PickItem => ({
  id: partKey(c.kind, c.id), name: c.kind === "site" ? siteName(c.id) : c.name, detail: c.description || c.owner_email, group: GROUP[c.kind], icon: KIND_ICON[c.kind], reason: whyNot(c, mine.has(partKey(c.kind, c.id))),
});

/** What was refused, one by one, while the others were added. */
function Partly({ result, names, onClose }: { result: BulkResult; names: Record<string, string>; onClose: () => void }) {
  return (
    <Sheet open title={`${plural(result.applied.length, "part")} added, ${result.skipped.length} not added`} onClose={onClose} dirty={false} footer={<Button type="button" onClick={onClose}>Close</Button>}>
      <ul className="divide-y">{result.skipped.map((f) => <li key={f.id} className="grid gap-0.5 py-2"><b className="wrap-anywhere">{names[f.id] ?? f.id}</b><span className="text-muted-foreground">{sentence(f.reason)}</span></li>)}</ul>
    </Sheet>
  );
}

/** Adds automations, webhook sources and sites (#3373). */
export function AddPartsSheet({ detail, id, admin, onClose }: AppPage & { onClose: () => void }) {
  const [chosen, setChosen] = useState<string[]>([]);
  const [names, setNames] = useState<Record<string, string>>({});
  const [partly, setPartly] = useState<BulkResult | null>(null);
  const parts = useParts(id);
  const mine = new Set(detail.parts.map((p) => partKey(p.kind, p.id)));
  const source: PickSource = {
    word: ["part", "parts"],
    placeholder: "Search automations, sites…",
    search: (text, signal) => findCandidates(id, text, signal).then((a) => ({ items: a.items.map((c) => itemOf(c, mine)), total: a.total })),
    whenEmpty: "There is nothing you can add yet. Make an automation or a site first.",
  };
  if (partly) return <Partly result={partly} names={names} onClose={onClose} />;
  const who = admin ? "A part can belong to one application only." : "You can add your own automations and sites. Only an administrator can add webhook sources. A part can belong to one application only.";
  return (
    <Sheet
      open
      title="Add parts"
      about={detail.application.name}
      onClose={onClose}
      dirty={chosen.length > 0}
      busy={parts.isPending}
      onSubmit={() => parts.mutate({ action: "add", ids: chosen, name: chosen.length === 1 ? names[chosen[0]!] : undefined }, { onSuccess: (r) => (r.skipped.length ? setPartly(r) : onClose()) })}
      failure={refusal("The parts were not added.", parts.error)}
      footer={<Buttons onClose={onClose} act={chosen.length ? `Add ${plural(chosen.length, "part")}` : "Add parts"} busy={parts.isPending} doing="Adding…" again={parts.isError} />}
    >
      <PickManyField
        label="Parts"
        required
        missing="Choose a part."
        source={source}
        value={chosen}
        onChange={(next, items) => { setChosen(next); setNames({ ...names, ...Object.fromEntries(items.map((i) => [i.id, i.name])) }); }}
        help={`${who} ${neverReleased(detail) ? "The first release" : "The next release"} puts the current version of each part into use.`}
      />
    </Sheet>
  );
}
