import { useState, type ReactNode } from "react";
import { Copy, Eye } from "lucide-react";

import type { PlatformRule, PlatformText, TextName } from "@/api/admin/hooks/texts";
import { SectionCard } from "@/components/patterns/SectionCard";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { copyText } from "@/lib/copyLink";
import { personaPage } from "@/lib/peopleWords";
import { InnerLink } from "@/pages/connections/InnerLink";
import { ADDED, DOES, WORDS } from "./words";

interface Props {
  name: TextName;
  text: PlatformText;
  /** The text on the page, saved or not. */
  value: string;
  dirty: boolean;
  onRetry: () => void;
  go: (path: string) => void;
}

function Rules({ rules, onRetry }: { rules?: PlatformRule[]; onRetry: () => void }) {
  if (!rules?.length) return <NotLoaded small what="The platform’s own rules" onRetry={onRetry} />;
  return (
    <>
      <p className="text-muted-foreground">You do not need to repeat this. Each assistant reads only about tools that its persona may use.</p>
      <ul className="mt-2 grid gap-2">
        {rules.map((r) => <li key={`${r.tool} ${r.short}`} className="wrap-anywhere">{r.short} <span className="block text-muted-foreground">For <code className="font-mono text-code">{r.tool}</code></span></li>)}
      </ul>
    </>
  );
}

const Part = ({ title, children }: { title: string; children: ReactNode }) => <section className="grid gap-1.5 border-t pt-3 first:border-t-0 first:pt-0"><h3 className="font-semibold">{title}</h3>{children}</section>;
const Bullets = ({ items }: { items: string[] }) => <ul className="grid list-disc gap-1 pl-5">{items.map((t) => <li key={t}>{t}</li>)}</ul>;
const Yours = ({ value }: { value: string }) => (value.trim() ? <MarkdownRenderer content={value} bare /> : <p className="text-muted-foreground">Nothing is written.</p>);

/** All that assistants read, in the order they read it, as words that can be copied. */
function wholeText({ name, text, value }: Props): string {
  if (name === "description") return `${text.platform}\n\n${value}`;
  return [...(text.rules ?? []).map((r) => `- ${r.text}`), "", value, "", ...ADDED.map((t) => `- ${t}`)].join("\n");
}

function WholeText({ onClose, ...props }: Props & { onClose: () => void }) {
  const { name, text, value, dirty, onRetry } = props;
  return (
    <Sheet
      open
      onClose={onClose}
      title="What assistants get"
      about={dirty ? "With your changes, which are not saved yet" : undefined}
      footer={<><Button type="button" variant="outline" onClick={() => copyText(wholeText(props), "The text")}><Copy aria-hidden />Copy</Button><Button type="button" onClick={onClose}>Close</Button></>}
    >
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        {name === "description" ? (
          <>
            <Part title="Name of the platform"><p className="wrap-anywhere">{text.platform}</p></Part>
            <Part title="From you"><Yours value={value} /></Part>
          </>
        ) : (
          <>
            <Part title="From the platform">{text.rules?.length ? <Bullets items={text.rules.map((r) => r.text)} /> : <NotLoaded small what="The platform’s own rules" onRetry={onRetry} />}</Part>
            <Part title="From you"><Yours value={value} /></Part>
            <Part title="Added for each conversation"><Bullets items={ADDED} /></Part>
          </>
        )}
      </div>
    </Sheet>
  );
}

function Personas({ text: { personas }, go }: Pick<Props, "text" | "go">) {
  if (personas.length === 0) return null;
  return (
    <div className="grid gap-1.5">
      <h3 className="font-semibold">Personas with a text of their own</h3>
      <ul className="grid gap-1.5">
        {personas.map((p) => <li key={p.name} className="wrap-anywhere"><InnerLink to={personaPage(p.name)} go={go}>{p.title}</InnerLink> <span className="text-muted-foreground">{DOES[p.does]}</span></li>)}
      </ul>
    </div>
  );
}

/** What assistants read of this text, and what the platform puts around it. */
export function WhatTheyGet(props: Props) {
  const { name, text, onRetry } = props;
  const [whole, setWhole] = useState(false);
  const [rules, setRules] = useState(false);
  return (
    <SectionCard title="What assistants get">
      <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-3">
        <p>{WORDS[name].gets}</p>
        {name === "instructions" && (
          <div className="grid w-full grid-cols-[minmax(0,1fr)] justify-items-start gap-1.5">
            <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={rules} onClick={() => setRules(!rules)}>What the platform says already</Button>
            {rules && <div className="w-full"><Rules rules={text.rules} onRetry={onRetry} /></div>}
          </div>
        )}
        <Button type="button" variant="outline" onClick={() => setWhole(true)}><Eye aria-hidden />See the whole text</Button>
        <Personas {...props} />
      </div>
      {whole && <WholeText {...props} onClose={() => setWhole(false)} />}
    </SectionCard>
  );
}

/** What belongs in this text, with an example, and where the rest goes. */
export function WhatToWrite({ name, go }: Pick<Props, "name" | "go">) {
  const { tips, example, other } = WORDS[name];
  return (
    <SectionCard title="What to write">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <Bullets items={tips} />
        <div className="grid gap-1.5">
          <h3 className="font-semibold">For example</h3>
          <blockquote className="border-l-2 pl-3">{example}</blockquote>
        </div>
        <p className="text-muted-foreground">{other.about} <InnerLink inText to={other.path} go={go}>{other.label}</InnerLink></p>
      </div>
    </SectionCard>
  );
}
