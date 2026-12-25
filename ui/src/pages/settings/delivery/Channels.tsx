import { useContext, useRef, useState } from "react";
import { Megaphone, Plus } from "lucide-react";

import { useDeleteChannel, useSaveChannel, useTestChannel, type Channel, type ChannelKind } from "@/api/admin/hooks/channels";
import { readSection } from "@/api/admin/hooks/settingSections";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Say } from "@/components/ui/say";
import { useFocusAfter } from "@/lib/boardFocus";
import { saySaveFailed } from "@/lib/detail";
import { finds } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { GoContext, GoTo } from "../section/go";
import { PLACES, toDeliveriesOf } from "../section/places";
import { CHANNEL_KINDS } from "../section/recipients";
import { Section } from "../section/Section";
import { useListSection } from "../section/useListSection";
import { formOf, inputOf, sayUse, standingOf, type ChannelFacts, type ChannelState } from "./channel";
import { ChannelRow, type Tried } from "./ChannelRow";
import { ChannelSheet } from "./ChannelSheet";

interface Listed {
  channels: Channel[];
  kinds: ChannelKind[];
}

type Open = { edit?: string } | null;
type Asked = { kind: "off" | "delete"; name: string } | null;

const SEARCHED_FROM = 7;
const PAGE = 25;
const WHAT = "A channel is a place where alerts, reports and messages of automations are posted: a Slack or Mattermost channel, another program, or a list of email addresses.";

/** Turning channels on and off, trying them and deleting them. */
function useActs(versionOf: (name: string) => string | undefined) {
  const put = useSaveChannel();
  const del = useDeleteChannel();
  const test = useTestChannel();
  const [tried, setTried] = useState<Record<string, Tried>>({});
  const say = (name: string, t: Tried) => setTried((all) => ({ ...all, [name]: t }));
  const turn = async (name: string, on: boolean) => {
    // Read again first: only this one value is to change, and Undo may come after somebody edited the rest.
    const now = await readSection<Listed, ChannelFacts>("channels");
    const channel = now.settings.channels.find((c) => c.name === name);
    if (!channel) throw new Error(`${name} was deleted meanwhile.`);
    await put.mutateAsync({ name, input: { ...inputOf(formOf(channel), on), repeat_after: channel.repeat_after }, version: now.versions?.[name]?.version });
  };
  const turnOn = async (name: string) => {
    try {
      await turn(name, true);
      toast({ text: `${name} is on` });
    } catch (err) {
      toast({ text: `${name} was not turned on. ${saySaveFailed(err)}` });
    }
  };
  const turnOff = async (name: string) => {
    await turn(name, false);
    toast({ text: `${name} is turned off`, undo: () => void turnOn(name) });
  };
  const remove = async (name: string) => {
    await del.mutateAsync({ name, version: versionOf(name) });
    toast({ text: `${name} is deleted` });
  };
  const run = async (name: string) => {
    say(name, { running: true });
    try {
      say(name, { running: false, result: await test.mutateAsync(name) });
    } catch (err) {
      say(name, { running: false, failed: (err as Error).message });
    }
  };
  return { tried, turnOn, turnOff, remove, run };
}

export function Channels() {
  const s = useListSection<Partial<Listed>, ChannelFacts>("channels");
  const [open, setOpen] = useState<Open>(null);
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const add = !s.still && <Button type="button" data-focus="add" onClick={() => setOpen({})}><Plus aria-hidden />Add a channel</Button>;
  const close = (name?: string) => {
    focus(name ? `edit:${name}` : "add");
    setOpen(null);
  };
  return (
    <div ref={box}>
      <Section
        of={s}
        title="Channels"
        about="Places where alerts, reports and messages of automations are posted. People and automations choose them by name."
        actions={<><GoTo to={PLACES.deliveryHistory} variant="outline">Open Delivery history</GoTo>{add}</>}
      >
        {/* A platform without channels answers no list, and the section says why. */}
        {({ channels, kinds = [] }) => channels && (
          <>
            {channels.length === 0 ? <Say icon={Megaphone} title="There are no channels yet">{WHAT}</Say> : <List channels={channels} facts={s.facts} still={s.still} versionOf={s.versionOf} onEdit={(edit) => setOpen({ edit })} />}
            {open && (
              <ChannelSheet
                channel={channels.find((c) => c.name === open.edit)}
                version={open.edit && s.versionOf(open.edit)}
                taken={channels.map((c) => c.name)}
                kinds={kinds}
                onClose={() => close(open.edit)}
                onSaved={close}
              />
            )}
          </>
        )}
      </Section>
    </div>
  );
}

interface ListProps {
  channels: Channel[];
  facts?: ChannelFacts;
  still: boolean;
  versionOf: (name: string) => string | undefined;
  onEdit: (name: string) => void;
}

const matches = (c: Channel, text: string) => finds({ id: c.name, name: c.name, words: [c.description, CHANNEL_KINDS[c.kind].name, c.target, c.connection].join(" ") }, text);

function List({ channels, facts, still, versionOf, onEdit }: ListProps) {
  const go = useContext(GoContext);
  const acts = useActs(versionOf);
  const [text, setText] = useState("");
  const [bad, setBad] = useState(false);
  const [limit, setLimit] = useState(PAGE);
  const [asked, setAsked] = useState<Asked>(null);
  const states = new Map(facts?.channels.map((c) => [c.name, c]));
  const off = new Set(facts?.email_off.map((e) => e.toLowerCase()));
  const failing = (c: Channel) => standingOf(c, states.get(c.name)) === "failed";
  const broken = channels.filter(failing).length;
  const found = channels.filter((c) => (!text.trim() || matches(c, text)) && (!bad || failing(c)));
  const all = () => {
    setText("");
    setBad(false);
  };
  return (
    <Card role="region" aria-label="Channels" className="@container grid grid-cols-[minmax(0,1fr)] gap-3 p-3 md:p-4">
      <h2 className="font-semibold">{plural(channels.length, "channel")}</h2>
      {channels.length >= SEARCHED_FROM && (
        <div className="flex flex-wrap gap-2">
          <SearchInput type="search" className="max-w-100 flex-[1_1_14rem]" aria-label="Search the channels" placeholder="Search the channels" value={text} onChange={(e) => { setText(e.target.value); setLimit(PAGE); }} />
          {broken > 0 && <Button type="button" variant="outline" aria-pressed={bad} className="aria-pressed:bg-selected" onClick={() => setBad(!bad)}>{broken === 1 ? "1 does" : `${broken} do`} not deliver</Button>}
        </div>
      )}
      {found.length === 0 && <p role="status">No channel matches {text.trim() ? `“${text.trim().slice(0, 60)}”` : "this"}. <Button type="button" variant="link" className="px-1" onClick={all}>Show all</Button></p>}
      <ul aria-label="Channels">
        {found.slice(0, limit).map((c) => (
          <ChannelRow
            key={c.name}
            channel={c}
            state={states.get(c.name)}
            off={(c.recipients ?? []).filter((e) => off.has(e.toLowerCase()))}
            tried={acts.tried[c.name]}
            still={still}
            acts={{
              edit: () => onEdit(c.name),
              test: () => void acts.run(c.name),
              turn: (on) => (on ? void acts.turnOn(c.name) : setAsked({ kind: "off", name: c.name })),
              remove: () => setAsked({ kind: "delete", name: c.name }),
              history: () => go(toDeliveriesOf(c.name)),
            }}
          />
        ))}
      </ul>
      {found.length > limit && <div><Button type="button" variant="outline" onClick={() => setLimit(limit + PAGE)}>Show {PAGE} more</Button></div>}
      <Question asked={asked} state={asked ? states.get(asked.name) : undefined} known={facts !== undefined} onClose={() => setAsked(null)} acts={acts} />
    </Card>
  );
}

/** Names what stops working before a channel is turned off or deleted. */
function Question({ asked, state, known, onClose, acts }: { asked: Asked; state?: ChannelState; /** What uses it could be read. */ known: boolean; onClose: () => void; acts: ReturnType<typeof useActs> }) {
  const last = useRef(asked);
  if (asked) last.current = asked;
  const shown = last.current;
  if (!shown) return null;
  const uses = (state?.used_by ?? []).map(sayUse);
  const affected = uses.length ? { label: uses.length === 1 ? "1 place uses it" : `${uses.length} places use it`, items: uses } : undefined;
  const same = { open: asked !== null, onOpenChange: (open: boolean) => { if (!open) onClose(); }, affected };
  if (shown.kind === "off") {
    return <ConfirmDialog {...same} title={`Turn off ${shown.name}?`} description="Messages are refused until it is on again. They are not kept." confirmLabel="Turn it off" cancelLabel="Leave it on" onConfirm={() => acts.turnOff(shown.name).then(onClose)} />;
  }
  const loss = uses.length ? "They cannot post there any more, and you have to choose another channel for them." : known ? "Nothing uses it." : "What uses it could not be read.";
  return <ConfirmDialog {...same} title={`Delete ${shown.name}?`} description={`${loss} This cannot be undone.`} confirmLabel="Delete the channel" cancelLabel="Keep it" destructive onConfirm={() => acts.remove(shown.name).then(onClose)} />;
}

