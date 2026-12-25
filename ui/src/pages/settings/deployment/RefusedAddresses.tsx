import { useState } from "react";
import { CircleCheck, CircleX, Search } from "lucide-react";

import { useCheckAddress, type AddressAnswer } from "@/api/admin/hooks/refusedAddresses";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Form } from "@/components/ui/form";
import { TextField } from "@/components/ui/text-field";
import { saySaveFailed } from "@/lib/detail";
import { sayCount } from "@/lib/values";
import { Section } from "../section/Section";
import { Shortened } from "../section/Shortened";
import { useListSection } from "../section/useListSection";
import { addressProblem, KINDS, sayAddresses, type RefusedKind } from "./refused";

interface Facts {
  /** Those of the configuration file. No other setting can allow them. */
  denied: { range: string; addresses: number }[];
  always: RefusedKind[];
}

export function RefusedAddresses() {
  const s = useListSection<object, Facts>("refused-addresses");
  const denied = s.facts?.denied ?? [];
  return (
    <Section of={s} title="Refused addresses" about="Network addresses that the platform never connects to when it fetches something for a person, an automation, a document or a site.">
      {() => (
        <>
          <TryOne />
          {s.factsFailed ? <Card role="region" aria-label="Refused" className="p-3 md:p-4"><p>The list of refused addresses could not be read. <Button type="button" variant="link" className="px-1" onClick={s.section.onAgain}>Try again</Button></p></Card> : <><Denied denied={denied} /><Always kinds={s.facts?.always ?? []} /></>}
          <Block title="Not checked">
            <p>The addresses of connections and of the mail server, because an administrator enters them. Two exceptions: the addresses of an MCP connection that signs this portal up automatically, because the server chooses them, and further hosts of an API connection whose main address is public.</p>
          </Block>
        </>
      )}
    </Section>
  );
}

function Block({ title, count, about, children }: { title: string; count?: number; about?: string; children: React.ReactNode }) {
  return (
    <Card role="region" aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-3 p-3 wrap-anywhere md:p-4">
      <div>
        <h2 className="text-base font-semibold">{title}{count ? <span className="ml-1.5 font-normal text-muted-foreground">{sayCount(count)}</span> : null}</h2>
        {about && <p className="text-xs text-muted-foreground">{about}</p>}
      </div>
      {children}
    </Card>
  );
}

function TryOne() {
  const check = useCheckAddress();
  const [text, setText] = useState("");
  return (
    <Block title="Is an address refused?">
      <Form aria-label="Try an address" className="grid gap-3" onSubmit={() => check.mutate(text.trim())}>
        <TextField
          label="Website or address"
          required
          missing="Type an address or a website."
          max={2048}
          example="www.example.com"
          help="Type a website, or an address from an error message."
          check={addressProblem}
          value={text}
          onChange={(v) => { setText(v); check.reset(); }}
        />
        <div><Button type="submit" busy={check.isPending && "Looking it up…"}><Search aria-hidden />Check</Button></div>
      </Form>
      <div role="status">{check.isError ? <p className="text-destructive">It could not be checked. {saySaveFailed(check.error)}</p> : check.data && <Answer answer={check.data} />}</div>
    </Block>
  );
}

function Answer({ answer: { refused, not_found, says } }: { answer: AddressAnswer }) {
  if (not_found) return <p>{says}</p>;
  const [Sign, tone] = refused ? [CircleX, "text-destructive"] : [CircleCheck, "text-ok"];
  return <p><Sign aria-hidden className={`mr-1.5 inline size-4 align-[-3px] ${tone}`} />{says}</p>;
}

const SEARCHED_FROM = 13;

function Denied({ denied }: { denied: Facts["denied"] }) {
  const [text, setText] = useState("");
  const fits = denied.filter((d) => d.range.toLowerCase().includes(text.trim().toLowerCase()));
  return (
    <Block title="Refused by your company" count={denied.length} about={denied.length ? "No other setting can allow these." : undefined}>
      {denied.length >= SEARCHED_FROM && <SearchInput type="search" className="max-w-100" aria-label="Search the ranges" placeholder="Search the ranges" value={text} onChange={(e) => setText(e.target.value)} />}
      {denied.length === 0 && <p>None. Only the addresses below are refused.</p>}
      {denied.length > 0 && fits.length === 0 && <p role="status">No range contains the text “{text.trim().slice(0, 60)}”. To test an address, use the box above.</p>}
      <Shortened key={text} items={fits} first={12} step={50}>
        {(shown) => shown.length > 0 && <ul aria-label="Refused ranges">{shown.map((d) => <li key={d.range} className="flex flex-wrap items-center justify-between gap-x-3 border-t py-1.5"><code className="font-mono text-code">{d.range}</code><span className="text-xs text-muted-foreground">{sayAddresses(d.addresses)}</span></li>)}</ul>}
      </Shortened>
      <p>The list is in the configuration file, as <code className="font-mono text-code">egress.deny_cidrs</code>. Whoever installed the platform can change it there. It counts after a restart.</p>
    </Block>
  );
}

function Always({ kinds }: { kinds: RefusedKind[] }) {
  return (
    <Block title="Refused unless the configuration file allows it" about="These keep people from reaching your own network through the portal. It can allow an address for one purpose, such as fetching the description of an API.">
      <ul className="@container">
        {kinds.map((k) => {
          const { title, example, more } = KINDS[k.reason] ?? { title: "Other addresses", example: k.ranges[0] ?? "" };
          return (
            <li key={k.reason} className="grid gap-x-4 gap-y-1.5 border-t py-2 @2xl:grid-cols-2">
              <div><b className="font-medium">{title}</b><p className="text-xs text-muted-foreground">Such as {example}.{more && ` ${more}`}</p></div>
              <ul aria-label={`Ranges of ${title}`} className="flex flex-wrap content-start gap-1.5">{[...k.ranges, ...k.names].map((r) => <li key={r} className="rounded-sm border bg-background px-1.5"><code className="font-mono text-code">{r}</code></li>)}</ul>
            </li>
          );
        })}
      </ul>
    </Block>
  );
}
