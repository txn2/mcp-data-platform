import type { ReactNode } from "react";

import { useReferenceExamples } from "@/api/admin/hooks/referenceExamples";
import { Card } from "@/components/ui/card";
import { CopyLine } from "@/components/ui/code";
import { LoadingRows } from "@/components/ui/say";
import { GoTo } from "../section/go";
import { Section } from "../section/Section";
import { useListSection } from "../section/useListSection";

interface Word {
  scheme: string;
  /** The word that works on every platform. */
  canonical: string;
}

const Code = ({ children }: { children: ReactNode }) => <code className="font-mono text-code wrap-anywhere">{children}</code>;

export function References() {
  const s = useListSection<object, Word>("references");
  // "Change the prefix" below says where it is changed.
  const of = { ...s, section: { ...s.section, still: undefined } };
  return (
    <Section of={of} title="Link format" about="How references to items are written. A reference is a short text that people and assistants use to identify an item.">
      {() => (s.facts ? <Known {...s.facts} /> : <Card className="p-3 md:p-4"><p>The prefix could not be loaded. Reload the page in a minute.</p></Card>)}
    </Section>
  );
}

const Block = ({ title, about, children }: { title: string; about?: string; children: ReactNode }) => (
  <Card role="region" aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-3 p-3 md:p-4">
    <div><h2 className="text-base font-semibold">{title}</h2>{about && <p className="text-xs text-muted-foreground">{about}</p>}</div>
    {children}
  </Card>
);

function Known({ scheme, canonical }: Word) {
  const { examples, loading } = useReferenceExamples();
  const own = scheme !== canonical;
  return (
    <>
      <Block title="Every reference starts with this prefix">
        <CopyLine title="Prefix" text={scheme} />
        {own && <p>References that start with <Code>{canonical}:</Code> always work too.</p>}
      </Block>
      {(loading || examples.length > 0) && (
        <Block title="Examples" about="People copy them with “Copy reference” on a page. Assistants use them to cite their sources.">
          {loading ? <LoadingRows rows={3} /> : (
            <ul className="grid gap-4">
              {examples.map((e) => (
                <li key={e.kind} className="grid gap-1 border-t pt-3 first:border-t-0 first:pt-0">
                  <div className="flex flex-wrap items-baseline gap-x-2 wrap-anywhere"><GoTo to={e.path} className="-ml-1 px-1">{e.name}</GoTo><span className="text-xs text-muted-foreground">{e.kind}</span></div>
                  <CopyLine title="Reference" text={`${scheme}:${e.rest}`} />
                </li>
              ))}
            </ul>
          )}
        </Block>
      )}
      <Block title="Change the prefix">
        <p>
          This is set in the configuration file, as <Code>server.reference_scheme</Code>. Ask the server administrator to change it there and restart the platform. Existing references keep working if they start with <Code>{canonical}:</Code>
          {own && <>. Those with <Code>{scheme}:</Code> stop working when the word is changed</>}.
        </p>
      </Block>
    </>
  );
}
