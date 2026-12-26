import { useState } from "react";

import { findPrincipals, giveAccess, takeAccess, type Grant, type Principal } from "@/api/automations/access";
import { again, one as keyOf } from "@/api/automations/keys";
import { useWork } from "@/api/automations/one";
import { toastWithUndo } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayCount } from "@/lib/values";
import { useQueryClient } from "@tanstack/react-query";
import type { One } from "../page/useOne";
import { quoted, titleOf, whyNot } from "../words";
import { idOfGrant, KIND, nameOfGrant, sayWhoItIs } from "./accessWords";

const MOST = 200;

const itemOf = (p: Principal, has: Set<string>): PickItem => ({
  id: idOfGrant(p),
  name: nameOfGrant(p),
  detail: [sayWhoItIs(p), p.note].filter(Boolean).join(". "),
  group: KIND[p.principal_kind].group,
  icon: KIND[p.principal_kind].icon,
  reason: has.has(idOfGrant(p)) ? "Has access already" : undefined,
});

/** The kind stands before the first colon, the name may have some of its own. */
function readId(id: string): Pick<Principal, "principal_kind" | "principal"> {
  const at = id.indexOf(":");
  return { principal_kind: id.slice(0, at) as Principal["principal_kind"], principal: id.slice(at + 1) };
}

/** Lets personas, roles and API keys run the automation. */
export function GiveAccess({ one, grants, onClose }: { one: One; grants: Grant[]; onClose: () => void }) {
  const { id, row } = one;
  const qc = useQueryClient();
  const work = useWork();
  const [chosen, setChosen] = useState<PickItem[]>([]);
  const has = new Set(grants.map(idOfGrant));
  const source: PickSource = {
    word: ["persona, key or role", "personas, keys and roles"],
    placeholder: "Search personas, API keys and roles",
    search: async (q, signal) => {
      const { items, total } = await findPrincipals(id, q, signal);
      return { items: items.map((p) => itemOf(p, has)), total };
    },
  };
  const n = chosen.length;
  const send = () => {
    if (n === 0) return;
    const given = chosen.map((c) => readId(c.id));
    work.mutate(async () => {
      await giveAccess(id, given);
      onClose();
      const after = () => void again(qc, [...keyOf(id), "grants"]);
      toastWithUndo(n === 1 ? `${KIND[given[0]!.principal_kind].name} ${quoted(chosen[0]!.name)} has access` : `${sayCount(n)} have access now`, () => Promise.all(given.map((g) => takeAccess(id, g))), after);
    });
  };
  const busy = work.isPending;
  return (
    <Sheet
      open
      kind="small"
      title="Give access"
      about={titleOf(row)}
      dirty={n > 0}
      busy={busy}
      onClose={onClose}
      onSubmit={send}
      failure={work.isError && <Note tone="error" title="Access could not be given">{whyNot(work.error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Saving…"}>{n > 1 ? `Give access to ${sayCount(n)}` : "Give access"}</Button></>}
    >
      <p>They can run it, and they see everything about the runs that they started. They cannot change it. Each run works with the access of the person who last saved the automation, not with theirs.</p>
      <PickManyField
        label="Persona, API key or role"
        required
        missing="Select who gets access."
        help="A persona is set up in this portal. A role comes from your sign-in system. An API key is for a program."
        source={source}
        max={MOST}
        known={chosen}
        value={chosen.map((c) => c.id)}
        onChange={(_, items) => setChosen(items)}
      />
    </Sheet>
  );
}
