import { useRef, useState } from "react";

import { useDNSPreview } from "@/api/admin/hooks/siteChecks";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import { ipProblem, isHost } from "./hosts";
import { PLACEHOLDERS, unknownWords } from "./sitesPlan";

const LONGEST = 4000;
const PAUSE_MS = 300;

/** What people read when they add their own domain to a site, with the words that are filled in for each of them. */
export function Instructions({ label, value, onChange, addresses }: { label: string; value: string; onChange: (value: string) => void; addresses: string[] }) {
  const box = useRef<HTMLDivElement>(null);
  const unknown = unknownWords(value);
  const put = (word: string) => {
    const area = box.current?.querySelector("textarea");
    const [from, to] = area ? [area.selectionStart, area.selectionEnd] : [value.length, value.length];
    const text = `{{${word}}}`;
    onChange(value.slice(0, from) + text + value.slice(to));
    requestAnimationFrame(() => {
      area?.focus();
      area?.setSelectionRange(from + text.length, from + text.length);
    });
  };
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <TextAreaField
        label={label}
        rows={9}
        max={LONGEST}
        value={value}
        onChange={onChange}
        check={() => (unknown.length ? `Nothing is filled in for ${unknown.slice(0, 3).map((w) => `{{${w.slice(0, 40)}}}`).join(", ")}.` : "")}
        help="People see this when they add their own domain to a site. Put in a word below, and it is filled in for each domain. You can use Markdown. Put no secrets here: everyone who adds a domain sees this, and assistants read it too."
      />
      <div role="group" aria-label="Put in" className="flex flex-wrap gap-1.5">
        {PLACEHOLDERS.map(({ word, means }) => (
          <Button key={word} type="button" variant="outline" title={means} aria-label={`Put in ${word}: ${means}`} className="font-mono text-code" onClick={() => put(word)}>{`{{${word}}}`}</Button>
        ))}
      </div>
      <Preview text={value} addresses={addresses} />
    </div>
  );
}

/** The text as somebody with that domain reads it, filled in by the server. */
function Preview({ text, addresses }: { text: string; addresses: string[] }) {
  const [host, setHost] = useState("shop.example.com");
  const typed = host.trim().toLowerCase();
  const fits = isHost(typed) && !/[*:]/.test(typed);
  // As one string: a new object each time would never settle.
  const settled = useDebounced(JSON.stringify({ hostname: typed, text, domain_addresses: addresses.filter((a) => !ipProblem(a)) }), PAUSE_MS);
  const preview = useDNSPreview(JSON.parse(settled) as { hostname: string; text: string }, Boolean(text.trim()) && fits);
  const says = () => {
    if (!fits) return <p className="text-muted-foreground">Type a domain, such as shop.example.com.</p>;
    if (!text.trim()) return <p className="text-muted-foreground">Without instructions, people see only the name of the domain and whether it works.</p>;
    if (preview.isError) return <p className="text-destructive">The preview could not be made. <Button type="button" variant="link" className="px-1" onClick={() => void preview.refetch()}>Try again</Button></p>;
    return preview.data ? <MarkdownRenderer content={preview.data.dns_instructions ?? ""} bare /> : <p className="text-muted-foreground">Loading…</p>;
  };
  return (
    <>
      <div className="max-w-100"><TextField label="Preview for the domain" required max={253} value={host} onChange={setHost} /></div>
      <div role="region" aria-label="Preview" tabIndex={0} className="max-h-100 overflow-auto rounded-md border bg-card p-3 wrap-anywhere">{says()}</div>
    </>
  );
}
