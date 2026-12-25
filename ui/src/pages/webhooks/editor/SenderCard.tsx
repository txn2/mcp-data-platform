import { Pencil, Webhook } from "lucide-react";

import type { WebhookAuthMode, WebhookHandshake } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { ListField, RadioField, type Option } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { DurationField } from "@/components/ui/quantity-field";
import { Note } from "@/components/ui/say";
import { SecretField } from "@/components/ui/secret-field";
import { TextField } from "@/components/ui/text-field";
import { copyText } from "@/lib/copyLink";
import type { PickItem, PickSource } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { SENDERS, TESTS } from "../senders";
import { wrongHeader, wrongSecret, wrongUser } from "./checks";
import { useSourceEditor } from "./context";
import { byHand, DAY, inAddress, senderOf, type Draft } from "./draft";
import { Card, Code, PathField } from "./parts";
import { chooseMode, chooseSender, hasSignature, makeSecret, makesSecret, secretName } from "./sender";
import { SignaturePart } from "./SignaturePart";

const lower = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

const HAND: PickItem = { id: "hand", name: "Another sender", detail: "You say how its requests are recognized", group: "Not in the list", icon: Pencil };
const KNOWN: PickItem[] = Object.entries(SENDERS).map(([id, s]) => ({ id, name: s.name, detail: `Needs its ${lower(s.secret)}`, group: "Known senders", icon: Webhook }));
const SOURCE: PickSource = { word: ["sender", "senders"], placeholder: "Search senders", items: [HAND, ...KNOWN] };

const WAYS: Option<WebhookAuthMode>[] = [
  { value: "hmac", label: "A signature in a header", help: <>The usual way. The secret itself is not sent. <Code>X-Signature: sha256=9f0c2b…</Code></> },
  { value: "header_token", label: "The secret in a header", help: <Code>X-Token: the-secret</Code> },
  { value: "body_token", label: "The secret in the body", help: <Code>{'{"token": "the-secret", …}'}</Code> },
  { value: "basic", label: "A user and a password", help: <Code>Authorization: Basic …</Code> },
  { value: "jwt", label: "A signed token (JWT)", help: <>The sender signs it with the secret (HS256). <Code>Authorization: Bearer eyJ…</Code></> },
  { value: "ed25519", label: "A signature with a key pair (Ed25519)", help: "The sender keeps the private key and gives you the public one." },
  { value: "path_token", label: "The secret in the address", help: "For a sender where you can enter only an address." },
];

/** The one more thing that some of the ways need. */
function WayFields() {
  const { draft, auth } = useSourceEditor();
  const { mode, username, header, token_path: field } = draft.auth;
  if (mode === "basic") return <TextField label="User" required max={200} check={wrongUser} value={username ?? ""} onChange={(v) => auth({ username: v })} />;
  if (mode === "header_token" || mode === "jwt") return <TextField label="Header" required max={200} example="X-Token" code check={wrongHeader} value={header ?? ""} onChange={(v) => auth({ header: v })} />;
  if (mode !== "body_token") return null;
  return (
    <PathField
      label="Field with the secret" required star missing="Choose the field with the secret." value={field} onChange={(v) => auth({ token_path: v })}
      help="In a list, [*] stands for every entry, such as value[*].token. The portal takes the secret out before it stores the event."
    />
  );
}

const MADE = "A secret is made. Copy it now. After saving, nobody can read it here.";
const LONGEST_OVERLAP = 30;

/** Whether the stored secret can still be the one of the chosen sender. */
function isStored(start: Draft, draft: Draft): boolean {
  const key = (d: Draft) => d.auth.mode === "ed25519";
  return start.secret === null && senderOf(draft) === senderOf(start) && key(draft) === key(start);
}

/** A new secret, for one that somebody makes here and enters at the sender. */
function MakeSecret({ secret }: { secret: string }) {
  const { set } = useSourceEditor();
  return (
    <div className="flex flex-wrap gap-2">
      <Button type="button" variant="outline" onClick={() => { set({ secret: makeSecret() }); toast({ text: MADE }); }}>Make a secret</Button>
      {secret && <Button type="button" variant="link" onClick={() => copyText(secret, "The secret")}>Copy the secret</Button>}
    </div>
  );
}

function OldSecret() {
  const { draft, set } = useSourceEditor();
  return (
    <DurationField
      label="Take the old secret too, for" required min={0} max={LONGEST_OVERLAP * DAY} units={["m", "h", "d"]} example="1 day" value={draft.overlap} onChange={(overlap) => set({ overlap })}
      help="Until then both work, so that nothing is refused while you change it at the sender. With 0, the old one stops at once."
    />
  );
}

function SecretPart() {
  const { draft, start, set } = useSourceEditor();
  const name = secretName(draft);
  const { secret, auth: { mode, secret_encoding } } = draft;
  const stored = isStored(start, draft);
  const wrong = (v: string) => wrongSecret(v, { mode, sender: senderOf(draft), base64: secret_encoding === "base64" });
  return (
    <div data-part="password" className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
      {start.secret === null && !stored && <Note>You chose another sender, so its secret has to be entered.</Note>}
      <SecretField label={name} required missing={`Enter the ${lower(name)}.`} help="After saving, nobody can read it here." stored={stored && "Saved with this source"} value={secret} onChange={(v) => set({ secret: v })} check={wrong} />
      {secret !== null && makesSecret(draft) && <MakeSecret secret={secret} />}
      {inAddress(draft) && <Note tone="warn" title="Whoever sees the address can send events.">Servers on the way may write it into their logs. Choose another way if the sender has one.</Note>}
      {start.secret === null && secret && <OldSecret />}
    </div>
  );
}

const TEST_LIST = Object.entries(TESTS).map(([value, { choice }]) => ({ value, label: choice }));

function AddressTest() {
  const { draft: { config: { handshake, challenge_field: field } }, config } = useSourceEditor();
  return (
    <>
      <ListField
        label="How does the sender test the address?" required options={TEST_LIST} value={handshake ?? "none"} onChange={(v) => config({ handshake: v as WebhookHandshake })}
        help="If it says that it cannot verify the address, look in its instructions for what it expects."
      />
      {handshake === "challenge_echo" && <TextField label="Field with the word" required example="challenge" missing="Type the field that has the word." code check={(v) => (/[.[\]$]/.test(v) ? "Type the name of one field at the top of the body." : "")} value={field ?? "challenge"} onChange={(v) => config({ challenge_field: v })} />}
    </>
  );
}

/** Who sends the events, and how a request is known to come from there (#3491). */
export function SenderCard() {
  const { draft, start, set } = useSourceEditor();
  const sender = senderOf(draft);
  const hand = byHand(draft);
  return (
    <Card title="Sender">
      <PickOneField
        label="Who sends the events?" required missing="Choose the sender." help="If yours is not in the list, choose “Another sender”." source={SOURCE} known={SOURCE.items}
        value={sender || null} onChange={(v) => set(chooseSender(start, draft, v ?? ""))}
      />
      {hand && <RadioField label="How do you know that a request comes from the sender?" required options={WAYS} value={draft.auth.mode as WebhookAuthMode} onChange={(mode) => set(chooseMode(start, draft, mode))} />}
      {hand && <WayFields />}
      {sender && <SecretPart />}
      {hasSignature(draft) && <SignaturePart />}
      {hand && <AddressTest />}
    </Card>
  );
}
