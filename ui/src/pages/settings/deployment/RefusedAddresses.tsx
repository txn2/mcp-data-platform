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
    <Section of={s} title="Blocked addresses" about="Network addresses that the platform does not connect to on behalf of people, automations, documents or sites.">
      {() => (
        <>
          <TryOne />
          {s.factsFailed ? <Card role="region" aria-label="Blocked addresses" className="p-3 md:p-4"><p>The blocked addresses could not be loaded. <Button type="button" variant="link" className="px-1" onClick={s.section.onAgain}>Try again</Button></p></Card> : <><Denied denied={denied} /><Always kinds={s.facts?.always ?? []} /></>}
          <Block title="Not blocked">
            <p>The addresses of connections and of the mail server, because an administrator enters them. Exceptions: MCP connections that register automatically, and additional hosts of an API connection with a public main address, are checked.</p>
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
    <Block title="Check an address">
      <Form aria-label="Check an address" className="grid gap-3" onSubmit={() => check.mutate(text.trim())}>
        <TextField
          label="Website or address"
          required
          missing="Enter an address or a website."
          max={2048}
          example="www.example.com"
          help="Enter a website, or an address from an error message."
          check={addressProblem}
          value={text}
          onChange={(v) => { setText(v); check.reset(); }}
        />
        <div><Button type="submit" busy={check.isPending && "Checking…"}><Search aria-hidden />Check</Button></div>
      </Form>
      <div role="status">{check.isError ? <p className="text-destructive">The check failed. {saySaveFailed(check.error)}</p> : check.data && <Answer answer={check.data} />}</div>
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
    <Block title="Blocked by your company" count={denied.length} about={denied.length ? "No other setting can allow these addresses." : undefined}>
      {denied.length >= SEARCHED_FROM && <SearchInput type="search" className="max-w-100" aria-label="Search ranges" placeholder="Search ranges" value={text} onChange={(e) => setText(e.target.value)} />}
      {denied.length === 0 && <p>None. Only the addresses below are blocked.</p>}
      {denied.length > 0 && fits.length === 0 && <p role="status">No ranges match “{text.trim().slice(0, 60)}”. To check a single address, use the field above.</p>}
      <Shortened key={text} items={fits} first={12} step={50}>
        {(shown) => shown.length > 0 && <ul aria-label="Blocked ranges">{shown.map((d) => <li key={d.range} className="flex flex-wrap items-center justify-between gap-x-3 border-t py-1.5"><code className="font-mono text-code">{d.range}</code><span className="text-xs text-muted-foreground">{sayAddresses(d.addresses)}</span></li>)}</ul>}
      </Shortened>
      <p>The list is in the configuration file, as <code className="font-mono text-code">egress.deny_cidrs</code>. Ask the server administrator to change it there. Changes take effect after a restart.</p>
    </Block>
  );
}

function Always({ kinds }: { kinds: RefusedKind[] }) {
  return (
    <Block title="Blocked by default" about="Prevents access to your internal network through the portal. The configuration file can allow an address for a specific purpose, such as reading an API description.">
      <ul className="@container">
        {kinds.map((k) => {
          const { title, example, more } = KINDS[k.reason] ?? { title: "Other addresses", example: k.ranges[0] ?? "" };
          return (
            <li key={k.reason} className="grid gap-x-4 gap-y-1.5 border-t py-2 @2xl:grid-cols-2">
              <div><b className="font-medium">{title}</b><p className="text-xs text-muted-foreground">Such as {example}.{more && ` ${more}`}</p></div>
              <ul aria-label={`Ranges: ${title}`} className="flex flex-wrap content-start gap-1.5">{[...k.ranges, ...k.names].map((r) => <li key={r} className="rounded-sm border bg-background px-1.5"><code className="font-mono text-code">{r}</code></li>)}</ul>
            </li>
          );
        })}
      </ul>
    </Block>
  );
}
