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
  // "Changing the word" below says where it is changed.
  const of = { ...s, section: { ...s.section, still: undefined } };
  return (
    <Section of={of} title="References" about="The short text that names one thing in this portal, so that people and assistants can point to it.">
      {() => (s.facts ? <Known {...s.facts} /> : <Card className="p-3 md:p-4"><p>The word could not be read. Load the page again in a minute.</p></Card>)}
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
      <Block title="Every reference here starts with this word">
        <CopyLine title="The word" text={scheme} />
        {own && <p>References that start with <Code>{canonical}:</Code> work too. They always will.</p>}
      </Block>
      {(loading || examples.length > 0) && (
        <Block title="Examples" about="People get one with “Copy reference” on a page. Assistants name their sources with them.">
          {loading ? <LoadingRows rows={3} /> : (
            <ul className="grid gap-4">
              {examples.map((e) => (
                <li key={e.kind} className="grid gap-1 border-t pt-3 first:border-t-0 first:pt-0">
                  <div className="flex flex-wrap items-baseline gap-x-2 wrap-anywhere"><GoTo to={e.path} className="-ml-1 px-1">{e.name}</GoTo><span className="text-xs text-muted-foreground">{e.kind}</span></div>
                  <CopyLine title="Its reference" text={`${scheme}:${e.rest}`} />
                </li>
              ))}
            </ul>
          )}
        </Block>
      )}
      <Block title="Changing the word">
        <p>
          It is set in the configuration file, as <Code>server.reference_scheme</Code>. Whoever installed the platform can change it there and restart the platform. References that people have already keep working if they start with <Code>{canonical}:</Code>
          {own && <>. Those with <Code>{scheme}:</Code> stop working when the word is changed</>}.
        </p>
      </Block>
    </>
  );
}
