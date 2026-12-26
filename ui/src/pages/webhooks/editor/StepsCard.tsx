import { Button } from "@/components/ui/button";
import { copyText } from "@/lib/copyLink";
import { SENDERS, type Sender } from "../senders";
import { addressOf } from "../words";
import { wrongSourceName } from "./checks";
import { useSourceEditor } from "./context";
import { inAddress, senderOf, type Draft } from "./draft";
import { Card, Code } from "./parts";
import { addressWith } from "./sender";

const lower = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

function stepsOf(sender: Sender): string[] {
  const secret = lower(sender.secret);
  const mine = sender.madeBy === "you";
  const first = mine
    ? "Create a secret here and copy it."
    : `Copy the ${secret} from ${sender.name} and enter it here.${sender.tests ? "" : " If it is shown only after the webhook is created, enter the URL there first."}`;
  return [
    first,
    ...(sender.tests ? [`Save this source. ${sender.name} verifies the URL as soon as you enter it.`] : []),
    `Enter the URL${mine ? " and the secret" : ""} in ${sender.name}.${sender.more ? ` ${sender.more}` : ""}`,
  ];
}

const byYourself = (draft: Draft): string[] => [
  `Enter the URL at the sender${inAddress(draft) ? ", with a slash and the secret at the end" : ""}.`,
  ...(draft.auth.mode === "ed25519" || inAddress(draft) ? [] : ["Enter the same secret on both sides."]),
];

const GENERAL = ["standard_webhooks", "platform"];

const NO_SECRET = "Enter or create a secret first. The copied URL includes it.";
const NOT_SHOWN = "The stored secret cannot be viewed, so the URL you copy here does not include it. To get the full URL, replace the secret.";

/** The address of a source, to enter at the sender. */
function Address() {
  const { draft, isNew } = useSourceEditor();
  const named = !isNew || (draft.name !== "" && wrongSourceName(draft.name) === "");
  const address = addressOf(named ? draft.name : "…");
  const path = inAddress(draft);
  const whole = path && Boolean(draft.secret);
  return (
    <>
      <Code>{address}{path && "/<secret>"}</Code>
      {path && !whole && <p className="text-xs text-muted-foreground">{draft.secret === null ? NOT_SHOWN : NO_SECRET}</p>}
      <CopyAddress address={address} draft={draft} disabled={!named} />
    </>
  );
}

export function CopyAddress({ address, draft, ...button }: { address: string; draft: Draft } & Pick<React.ComponentProps<typeof Button>, "disabled" | "variant">) {
  const whole = inAddress(draft) && Boolean(draft.secret);
  return (
    <Button type="button" variant="outline" {...button} onClick={() => copyText(addressWith(address, draft), "The URL", whole ? "The URL with the secret was copied" : undefined)}>
      {whole ? "Copy URL with the secret" : "Copy URL"}
    </Button>
  );
}

/** What to do at the sender, with the address to copy. */
export function StepsCard() {
  const { draft } = useSourceEditor();
  const id = senderOf(draft);
  if (!id) return null;
  const sender = SENDERS[id];
  const steps = sender ? stepsOf(sender) : byYourself(draft);
  return (
    <Card title={sender && !GENERAL.includes(id) ? `In ${sender.name}` : "At the sender"}>
      <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2.5">
        <ol className="grid list-decimal gap-1.5 pl-5">{steps.map((step) => <li key={step}>{step}</li>)}</ol>
        <Address />
        {sender?.chat && <p className="text-xs text-muted-foreground">The portal stores the message but does not reply in the chat. To reply, use an endpoint of an automation.</p>}
      </div>
    </Card>
  );
}
