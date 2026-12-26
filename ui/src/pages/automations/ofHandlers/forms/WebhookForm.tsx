import { useMemo, useState } from "react";
import { ClipboardList, Database, Mail, Webhook, type LucideIcon } from "lucide-react";

import type { HandlersOf, SourceKind } from "@/api/automations/of";
import { findSources, type EventSource } from "@/api/automations/sources";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Fact, Facts, ItemLink } from "@/components/ui/values";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural, sayWhen } from "@/lib/values";
import type { One } from "../../page/useOne";
import { linkTo } from "../../routes";
import type { FormProps } from "./HandlerForm";
import { CannotStart, EnvironmentField, environmentOf, HandlerWindow, whyNotStart } from "./HandlerWindow";
import { LastEvent } from "./LastEvent";
import { useSaveHandler, type Said } from "./useSaveHandler";

// The events of a source start the automation (#3412).

const KINDS: Record<SourceKind, { group: string; icon: LucideIcon; starts: string }> = {
  system: { group: "Other systems", icon: Webhook, starts: "It starts once for each event that the source stores." },
  mailbox: { group: "Mailboxes", icon: Mail, starts: "It starts once for each message. The source sets which senders and folders are read." },
  database: { group: "Application databases", icon: Database, starts: "It starts once for each event that the source stores." },
  form: { group: "Forms", icon: ClipboardList, starts: "It starts once each time someone sends the form." },
};

function saySeen({ enabled, events, last_at: last }: EventSource): string {
  if (!enabled) return "Turned off";
  if (!last) return "No event yet";
  return `${events ? plural(events, "event") : "No event"} in the last 7 days, the last ${sayWhen(new Date(last))}`;
}

type Found = PickItem & { source: EventSource };

/** Where a source has a webhook of this automation already. */
const isUsed = (s: EventSource, environments: string[]) => (environments.length ? environments.every((e) => s.used.includes(e)) : s.used.length > 0);

function useSources(id: string, environments: string[], admin: boolean): PickSource {
  return useMemo(() => ({
    word: ["source", "sources"],
    placeholder: "Search sources",
    whenEmpty: admin ? "There are no webhook sources yet. Create one in Webhooks." : "You have no published form. Publish a form first, or ask an administrator to add the webhook.",
    search: async (text, signal) => {
      const { items, total } = await findSources(id, text, signal);
      const item = (s: EventSource): Found => ({ id: s.name, name: s.title || s.name, detail: `${s.title ? `${s.name}. ` : ""}${saySeen(s)}`, group: KINDS[s.kind].group, icon: KINDS[s.kind].icon, reason: isUsed(s, environments) ? "Has a webhook already" : undefined, source: s });
      return { items: items.map(item), total };
    },
  }), [id, environments, admin]);
}

/** What the chosen source means for the automation, with its newest event. */
function About({ one, source: s }: { one: One; source: EventSource }) {
  const form = s.kind === "form";
  const to = `/admin/webhooks/${encodeURIComponent(s.name)}`;
  return (
    <>
      {!s.enabled && <Note tone="warn" title={form ? "The source of this form is turned off." : "This source is turned off."}>{form ? "People cannot send the form" : "It takes no events"}, so nothing starts the automation until an administrator turns the source on.</Note>}
      <p>{KINDS[s.kind].starts} {one.admin && <ItemLink name="Open the source" href={linkTo(to)} onOpen={() => one.go(to)} />}</p>
      <LastEvent automation={one.id} source={s.name} form={form} />
    </>
  );
}

/** Two that are the same would start it twice, so an environment has one for each source. */
const takenFor = ({ handlers }: HandlersOf, source: string, except?: string) => handlers.filter((h) => h.type === "webhook" && h.event_source === source && h.handler !== except).map((h) => h.environment ?? "");

const PARTS: Said = [["Environment", (h) => h.environment ?? ""]];

function useWebhook({ one, of, now, onClose }: FormProps) {
  const [picked, setPicked] = useState<Found | null>(null);
  const [environment, setEnvironment] = useState(environmentOf(of.environments, now));
  const saving = useSaveHandler({
    automation: one.id, now, parts: PARTS, onClose,
    onTheirs: (theirs) => setEnvironment(theirs.environment ?? ""),
    say: () => (now ? `The webhook now runs in ${environment}` : "The webhook is added"),
  });
  const source = now?.event_source ?? picked?.id ?? "";
  const taken = takenFor(of, source, now?.handler);
  const send = () => {
    if (whyNotStart(one) || !source || taken.includes(environment)) return;
    saving.save(now ? { environment } : { kind: "webhook", event_source: source, ...(environment && { environment }) });
  };
  return { picked, setPicked, environment, setEnvironment, taken, send, saving };
}

const HELP = {
  admin: "A source receives events from another system, a mailbox, a database or a form.",
  owner: "You can choose the forms that you own. Other sources are added by an administrator.",
};

function SourceField({ one, of, value, onChange }: Pick<FormProps, "one" | "of"> & { value: Found | null; onChange: (item: Found | null) => void }) {
  const source = useSources(one.id, of.environments, one.admin);
  return <PickOneField label="Source" required missing="Choose a source." help={HELP[one.admin ? "admin" : "owner"]} source={source} known={value ? [value] : []} value={value?.id ?? null} onChange={(_, item) => onChange(item as Found | null)} error={value ? whyNotStart(one) : undefined} />;
}

export function WebhookForm(props: FormProps) {
  const { one, of, type, now, onClose } = props;
  const { picked, setPicked, environment, setEnvironment, taken, send, saving } = useWebhook(props);
  const { busy, failure, clash } = saving;
  const dirty = picked !== null || environment !== environmentOf(of.environments, now);
  return (
    <HandlerWindow one={one} type={type} now={now} title={now && "Move the webhook"} dirty={dirty} busy={busy} failure={failure} clash={clash} onClose={onClose} onSave={send}>
      <CannotStart one={one} type={type} what="An event" />
      {now
        ? <Facts><Fact label="Source">{now.source?.title || now.event_source}<span className="block text-xs text-muted-foreground">For another source, add a new webhook.</span></Fact></Facts>
        : <SourceField one={one} of={of} value={picked} onChange={setPicked} />}
      {picked && <About one={one} source={picked.source} />}
      <EnvironmentField environments={of.environments} value={environment} onChange={setEnvironment} taken={taken} />
    </HandlerWindow>
  );
}
