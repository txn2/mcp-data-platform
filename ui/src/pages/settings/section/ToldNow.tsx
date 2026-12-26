import { useState } from "react";

import { useChannels, type Channel } from "@/api/admin/hooks/channels";
import { useAlertTest, useResolvedRecipients, type AlertTest, type Recipients, type RecipientsView, type ToldPerson } from "@/api/admin/hooks/settingSections";
import { useNames } from "@/api/portal/hooks/names";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { finds } from "@/lib/picker";
import { plural } from "@/lib/values";
import { Beside } from "./Section";
import { GoTo } from "./go";
import { CHANNEL_KINDS, NOBODY } from "./recipients";
import { Said } from "./Said";

const FIRST = 5;
const PAGE = 30;
const SEARCHED_FROM = 9;
const MOST_EMAILS = 200;
const FEW_CHANNELS = 2;

interface ToldProps {
  id: string;
  /** Who is chosen in the form. */
  to: Recipients | undefined;
  /** The recipients differ from the saved ones. */
  changed: boolean;
  /** Something else in the section is not saved either. */
  dirty: boolean;
  /** The alert is turned off. */
  off?: boolean;
  /** Nothing can be saved, and so nothing be tried. */
  still?: boolean;
  /** Who hears anyway: "the owner of the automation". */
  owner?: string;
  /** When they hear, where that is not at once. */
  when?: string;
}

/** "3 people and 1 channel" */
const sayBoth = (people: number, channels: number) => [people && plural(people, "person", "people"), channels && plural(channels, "channel")].filter(Boolean).join(" and ");

const titleOf = ({ off, changed }: ToldProps) => {
  if (off) return "Recipients when turned on";
  return changed ? "Recipients after saving" : "Current recipients";
};

/** Who the alert reaches, counted and named, and a way to try it (#3503). */
export function ToldNow(props: ToldProps) {
  const { data, isError, refetch } = useResolvedRecipients(props.to ?? NOBODY);
  return (
    <Beside title={titleOf(props)}>
      {data && <Told {...props} view={data} />}
      {!data && !isError && <p role="status">Loading recipients…</p>}
      {!data && isError && (
        <>
          <p>The recipients could not be loaded. The alert is not affected.</p>
          <div><Button type="button" variant="outline" onClick={() => void refetch()}>Try again</Button></div>
        </>
      )}
    </Beside>
  );
}

function Nobody({ owner, still }: ToldProps) {
  if (owner) return <>Only {owner}.</>;
  return <><b>None.</b>{!still && " Add a person, persona or channel."}</>;
}

function Told({ view, ...props }: ToldProps & { view: RecipientsView }) {
  const { to, off, owner, when, still } = props;
  const both = sayBoth(view.told.length, view.channels);
  return (
    <>
      {off && <p>Turned off. No alerts are sent.</p>}
      <p role="status">
        {both ? <><b>{both}</b>{owner && `, and ${owner}`}{when && `. ${when}`}</> : <Nobody {...props} />}
      </p>
      {view.told.length > MOST_EMAILS && <p className="text-xs text-muted-foreground">Up to {MOST_EMAILS} people get an email. The others get a notification in their Inbox.</p>}
      <People view={view} />
      <ChannelsTold names={(to ?? NOBODY).channels.filter((c) => !view.unknown_channels.includes(c) && !view.disabled_channels.includes(c) && !view.disconnected_channels.includes(c))} />
      {both && !still && !off && <Test {...props} />}
    </>
  );
}

const sayWhy = (p: ToldPerson, view: RecipientsView): string => {
  if (view.no_account.includes(p.email)) return "No account. Receives the email but cannot open the page";
  const through = p.personas.slice(0, 2).map((name) => view.persona_options.find((o) => o.name === name)?.display_name || name);
  return through.length ? through.join(", ") : "Added individually";
};

function People({ view }: { view: RecipientsView }) {
  const [all, setAll] = useState(false);
  const { told } = view;
  return (
    <>
      {all ? <EveryPerson view={view} /> : <PeopleList view={view} people={told.slice(0, FIRST)} />}
      {told.length > FIRST && (
        <div><Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${told.length}`}</Button></div>
      )}
    </>
  );
}

/** All of them, a page at a time, with a search once there are more than a look takes in. */
function EveryPerson({ view }: { view: RecipientsView }) {
  const { told } = view;
  const [text, setText] = useState("");
  const [limit, setLimit] = useState(PAGE);
  const searched = told.length >= SEARCHED_FROM;
  // The search is over names, so all of them are read.
  const names = useNames(searched ? told.map((p) => p.email) : []);
  const found = text.trim() ? told.filter((p) => finds({ id: p.email, name: names[p.email.toLowerCase()] ?? p.email, email: p.email }, text)) : told;
  return (
    <>
      {searched && <SearchInput type="search" aria-label="Search recipients" placeholder="Search recipients" value={text} onChange={(e) => setText(e.target.value)} />}
      {found.length === 0 && <p role="status" className="text-muted-foreground">No recipients match “{text.trim().slice(0, 40)}”.</p>}
      <PeopleList view={view} people={found.slice(0, limit)} />
      {found.length > limit && <div><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setLimit(limit + PAGE)}>Show {PAGE} more</Button></div>}
    </>
  );
}

function PeopleList({ view, people }: { view: RecipientsView; people: ToldPerson[] }) {
  const names = useNames(people.map((p) => p.email));
  if (people.length === 0) return null;
  return (
    <ul aria-label="Current recipients">
      {people.map((p) => (
        <li key={p.email} className="grid border-t py-1.5 wrap-anywhere">
          <span>{names[p.email.toLowerCase()] ?? p.email}</span>
          <span className="text-xs text-muted-foreground">{sayWhy(p, view)}</span>
        </li>
      ))}
    </ul>
  );
}

const iconOf = (c: Channel | undefined) => CHANNEL_KINDS[c?.kind ?? "slack"];

function ChannelsTold({ names }: { names: string[] }) {
  const { data } = useChannels();
  if (names.length === 0) return null;
  if (names.length > FEW_CHANNELS) {
    return <p className="text-muted-foreground wrap-anywhere">{plural(names.length, "channel")}: {names.slice(0, FEW_CHANNELS).join(", ")} and {names.length - FEW_CHANNELS} more</p>;
  }
  return names.map((name) => {
    const { icon: Icon, name: kind } = iconOf(data?.channels.find((c) => c.name === name));
    return (
      <p key={name} className="flex items-center gap-1.5">
        <Icon aria-hidden className="size-3.5 shrink-0" />
        <span className="min-w-0 wrap-anywhere">{name}</span>
        <span className="text-muted-foreground">{kind}</span>
      </p>
    );
  });
}

function Test({ id, dirty }: ToldProps) {
  const test = useAlertTest(id);
  // What was tried is not what is in the form any more.
  const said = dirty ? null : <TestResult result={test.data} failed={test.error} />;
  return (
    <>
      <div>
        <Button type="button" variant="outline" busy={test.isPending && "Sending…"} reason={dirty ? "Save your changes before you send a test." : undefined} onClick={() => test.mutate()}>Send a test</Button>
      </div>
      <div role="status">{said}</div>
    </>
  );
}

function TestResult({ result, failed }: { result?: AlertTest; failed: Error | null }) {
  if (failed) return <Said>The test could not be sent: {failed.message.replace(/\.$/, "")}.</Said>;
  if (!result) return null;
  const refused = result.channels.filter((c) => !c.sent);
  const first = refused[0];
  if (!first) return <Said ok>Sent to {sayBoth(result.people.length, result.channels_sent) || "no recipients"}, marked as a test.</Said>;
  return (
    <>
      <Said>
        {first.name}{refused.length > 1 && ` and ${plural(refused.length - 1, "other channel")}`} rejected the test. {first.reason && `Response: ${first.reason}. `}
        {result.people.length > 0 && "The people were notified."}
      </Said>{" "}
      <GoTo to="/admin/settings/channels" className="px-1">Open Channels</GoTo>
    </>
  );
}
