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

const HAND: PickItem = { id: "hand", name: "Other sender", detail: "Enter the authentication settings yourself", group: "Other", icon: Pencil };
const KNOWN: PickItem[] = Object.entries(SENDERS).map(([id, s]) => ({ id, name: s.name, detail: `Requires ${lower(s.secret)}`, group: "Known senders", icon: Webhook }));
const SOURCE: PickSource = { word: ["sender", "senders"], placeholder: "Search senders", items: [HAND, ...KNOWN] };

const WAYS: Option<WebhookAuthMode>[] = [
  { value: "hmac", label: "Signature in a header (HMAC)", help: <>Recommended. The secret itself is not sent. <Code>X-Signature: sha256=9f0c2b…</Code></> },
  { value: "header_token", label: "Secret in a header", help: <Code>X-Token: the-secret</Code> },
  { value: "body_token", label: "Secret in the body", help: <Code>{'{"token": "the-secret", …}'}</Code> },
  { value: "basic", label: "Username and password", help: <Code>Authorization: Basic …</Code> },
  { value: "jwt", label: "Signed token (JWT)", help: <>The sender signs it with the secret (HS256). <Code>Authorization: Bearer eyJ…</Code></> },
  { value: "ed25519", label: "Signature with a key pair (Ed25519)", help: "The sender keeps the private key and gives you the public key." },
  { value: "path_token", label: "Secret in the URL", help: "For senders where you can enter only a URL." },
];

/** The one more thing that some of the ways need. */
function WayFields() {
  const { draft, auth } = useSourceEditor();
  const { mode, username, header, token_path: field } = draft.auth;
  if (mode === "basic") return <TextField label="Username" required max={200} check={wrongUser} value={username ?? ""} onChange={(v) => auth({ username: v })} />;
  if (mode === "header_token" || mode === "jwt") return <TextField label="Header" required max={200} example="X-Token" code check={wrongHeader} value={header ?? ""} onChange={(v) => auth({ header: v })} />;
  if (mode !== "body_token") return null;
  return (
    <PathField
      label="Field that contains the secret" required star missing="Choose the field that contains the secret." value={field} onChange={(v) => auth({ token_path: v })}
      help="In a list, [*] matches every entry, such as value[*].token. The secret is removed before the event is stored."
    />
  );
}

const MADE = "A secret was created. Copy it now. It cannot be viewed after you save the source.";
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
      <Button type="button" variant="outline" onClick={() => { set({ secret: makeSecret() }); toast({ text: MADE }); }}>Create secret</Button>
      {secret && <Button type="button" variant="link" onClick={() => copyText(secret, "The secret")}>Copy secret</Button>}
    </div>
  );
}

function OldSecret() {
  const { draft, set } = useSourceEditor();
  return (
    <DurationField
      label="Keep the old secret valid for" required min={0} max={LONGEST_OVERLAP * DAY} units={["m", "h", "d"]} example="1 day" value={draft.overlap} onChange={(overlap) => set({ overlap })}
      help="Both secrets work during this time, so that no requests are rejected while you change the sender. With 0, the old secret stops working immediately."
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
      {start.secret === null && !stored && <Note>You chose another sender. Enter its secret.</Note>}
      <SecretField label={name} required missing={`Enter the ${lower(name)}.`} help="It cannot be viewed after you save the source." stored={stored && "Saved with this source"} value={secret} onChange={(v) => set({ secret: v })} check={wrong} />
      {secret !== null && makesSecret(draft) && <MakeSecret secret={secret} />}
      {inAddress(draft) && <Note tone="warn" title="Anyone who knows the URL can send events.">The URL can appear in the logs of other servers. Use another method if the sender supports one.</Note>}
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
        label="URL verification method" required options={TEST_LIST} value={handshake ?? "none"} onChange={(v) => config({ handshake: v as WebhookHandshake })}
        help="If the sender reports that it cannot verify the URL, check its documentation for the expected response."
      />
      {handshake === "challenge_echo" && <TextField label="Field that contains the challenge" required example="challenge" missing="Enter the field that contains the challenge." code check={(v) => (/[.[\]$]/.test(v) ? "Enter the name of one field at the top level of the body." : "")} value={field ?? "challenge"} onChange={(v) => config({ challenge_field: v })} />}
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
        label="Sender" required missing="Choose a sender." help="If the sender is not in the list, choose “Other sender”." source={SOURCE} known={SOURCE.items}
        value={sender || null} onChange={(v) => set(chooseSender(start, draft, v ?? ""))}
      />
      {hand && <RadioField label="Authentication method" required options={WAYS} value={draft.auth.mode as WebhookAuthMode} onChange={(mode) => set(chooseMode(start, draft, mode))} />}
      {hand && <WayFields />}
      {sender && <SecretPart />}
      {hasSignature(draft) && <SignaturePart />}
      {hand && <AddressTest />}
    </Card>
  );
}
