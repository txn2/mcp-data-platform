import { useState, type ReactNode } from "react";

import { useSharePersonas } from "@/api/portal/hooks";
import type { NewShare } from "@/api/portal/hooks/assetList";
import type { SharePermission } from "@/api/portal/types";
import { recipientFrom, useRecipientSource, type Recipient } from "@/components/share/recipients";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import type { Nouns } from "@/lib/list";
import type { PickItem } from "@/lib/picker";
import { firstOf } from "@/lib/peopleWords";
import { plural } from "@/lib/values";

const COPY = { placeholder: "Search people and personas", guestDetail: "Invite as a guest", footer: "To invite someone without an account, enter their full email address." };

const shareOf = (r: Recipient, permission: SharePermission): NewShare =>
  r.persona ? { shared_with_persona: r.persona, permission } : { shared_with_email: r.email, permission: r.kind === "guest" ? "viewer" : permission };

/** Shares several things at once with the same people. One alone has the Share dialog, with everybody who has it. */
export function ShareManySheet({ nouns, count, others, mayEdit, also, state, onClose, onShare }: {
  nouns: Nouns;
  /** How many are chosen, and how many of them belong to other people. */
  count: number;
  others: number;
  /** What somebody who can edit may do. */
  mayEdit: string;
  /** What else sharing them does. */
  also?: string;
  state: { busy: boolean; failure: string };
  onClose: () => void;
  /** `whom` says who gets them: "Jordan Lee and 2 others". */
  onShare: (shares: NewShare[], whom: string) => void;
}) {
  const [chosen, setChosen] = useState<PickItem[]>([]);
  const [permission, setPermission] = useState<SharePermission>("viewer");
  const personas = useSharePersonas().data?.personas ?? [];
  const source = useRecipientSource(personas, COPY);
  const to = chosen.map((i) => recipientFrom(i, personas));
  const [one, many] = nouns;
  const send = () => onShare(to.map((r) => shareOf(r, permission)), firstOf(to.map((r) => r.name)));
  const none = others === count;
  return (
    <Sheet
      open
      onClose={onClose}
      kind="small"
      title="Share"
      about={plural(count, one, many)}
      dirty={chosen.length > 0}
      busy={state.busy}
      failure={state.failure && <Note tone="error">{state.failure}</Note>}
      onSubmit={send}
      footer={<><Button type="button" variant="outline" disabled={state.busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={state.busy && "Sharing…"} reason={none ? "Only the owner can share an item" : undefined}>Share</Button></>}
    >
      <Others n={others} nouns={nouns} />
      <PickManyField label="Give access to" required missing="Select a person or a persona." source={source} known={chosen} value={chosen.map((i) => i.id)} onChange={(_, items) => setChosen(items)} />
      {to.length > 0 && (
        <RadioField
          label="Permission"
          value={permission}
          onChange={setPermission}
          options={[{ value: "viewer", label: "Can view", help: "Open, download and comment." }, { value: "editor", label: "Can edit", help: mayEdit }]}
        />
      )}
      {to.some((r) => r.kind === "guest") && permission === "editor" && <p className="text-muted-foreground">Guests can only view.</p>}
      {also && <p className="text-muted-foreground">{also}</p>}
      <p className="text-muted-foreground">The {many} appear under “Shared with me”. No notifications are sent when you share several items at once.</p>
    </Sheet>
  );
}

function Others({ n, nouns: [one, many] }: { n: number; nouns: Nouns }): ReactNode {
  if (n === 0) return null;
  return <p className="text-muted-foreground">{plural(n, `${one} belongs`, `${many} belong`)} to other people and will not be shared.</p>;
}
