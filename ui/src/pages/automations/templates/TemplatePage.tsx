import { useState } from "react";
import { FileCode, SearchX } from "lucide-react";

import { useTemplate, type Template } from "@/api/automations/templates";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { DocumentCard } from "@/components/ui/document-parts";
import { Loading, Note, NotLoaded, Say } from "@/components/ui/say";
import { goBack } from "@/lib/goBack";
import { sayCount } from "@/lib/values";
import { Few } from "../parts/Few";
import { MAY_NOT_WRITE, useMayWrite } from "../parts/useMayWrite";
import { HOME } from "../routes";
import { nameOf, sayType } from "../run/values";
import type { Navigate } from "../words";
import { TemplateSteps } from "./TemplateSteps";
import { UseTemplateSheet } from "./UseTemplateSheet";

// A finished script of a vendor: what it does, and a copy of one's own (#3423).

const LONG = 400;

function Description({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  if (!text) return <p className="text-muted-foreground">The vendor wrote no description.</p>;
  const long = text.length > LONG;
  return (
    <div>
      <p className="wrap-anywhere">{long && !all ? `${text.slice(0, LONG).trimEnd()}…` : text}</p>
      {long && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>}
    </div>
  );
}

function Connection({ template: { vendor, choices = [], connections } }: { template: Template }) {
  const list = choices.length ? choices : connections.map((name) => ({ name, description: "" }));
  if (list.length === 0) return <DocumentCard title="Connection"><p>It needs no connection to {vendor}.</p></DocumentCard>;
  return (
    <DocumentCard title="Connection">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
        <p>{list.length === 1 ? `Your copy uses your only connection to ${vendor}.` : `You choose one of your ${sayCount(list.length)} connections to ${vendor}.`}</p>
        <Few items={list}>{(shown) => <ul className="grid gap-1.5">{shown.map((c) => <li key={c.name} className="wrap-anywhere"><b className="font-semibold">{c.name}</b>{c.description && <span className="block text-xs text-muted-foreground">{c.description}</span>}</li>)}</ul>}</Few>
      </div>
    </DocumentCard>
  );
}

function Asks({ template: { params } }: { template: Template }) {
  if (params.length === 0) return null;
  return (
    <DocumentCard title="What it asks for at each run">
      <Few items={params} most={8}>
        {(shown) => (
          <ul>
            {shown.map((p) => (
              <li key={p.name} className="border-t py-2 wrap-anywhere first:border-t-0">
                <b className="font-semibold">{nameOf(p)}</b>
                <span className="block text-xs text-muted-foreground">{sayType(p)}, {p.required && p.default === undefined ? "needed" : "can stay empty"}{p.description && `. ${p.description}`}</span>
              </li>
            ))}
          </ul>
        )}
      </Few>
    </DocumentCard>
  );
}

const Copy = () => (
  <DocumentCard title="Your copy">
    <ul className="list-disc pl-5"><li>It belongs to you, and it runs with your access.</li><li>You can change its code.</li><li>A new version of the template does not change it.</li></ul>
  </DocumentCard>
);

interface Props {
  catalog: string;
  name: string;
  onNavigate: Navigate;
}

function Everything({ template: t, onNavigate }: { template: Template; onNavigate: Navigate }) {
  const [using, setUsing] = useState(false);
  const writer = useMayWrite();
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <PageHeader
        backLabel="Automations"
        onBack={() => goBack(onNavigate, HOME)}
        icon={FileCode}
        title={t.name}
        subtitle={<span className="flex flex-wrap gap-x-3"><span>Template</span><span>From {t.vendor}</span><span>Version {sayCount(t.version)}</span></span>}
        actions={writer && <Button type="button" onClick={() => setUsing(true)}>Use this template…</Button>}
      />
      <Description text={t.description} />
      {!writer && <Note title="You can read this template, and not use it">{MAY_NOT_WRITE}</Note>}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3"><TemplateSteps template={t} /><CodeBlock title="Code" language="Python" text={t.source} /></div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3"><Copy /><Connection template={t} /><Asks template={t} /></div>
      </div>
      {using && <UseTemplateSheet template={t} onClose={() => setUsing(false)} onNavigate={onNavigate} />}
    </div>
  );
}

export function TemplatePage({ catalog, name, onNavigate }: Props) {
  const { data, error, refetch } = useTemplate(catalog, name);
  if (data) return <Everything template={data} onNavigate={onNavigate} />;
  const gone = (error as { status?: number } | null)?.status === 404;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <PageHeader backLabel="Automations" onBack={() => goBack(onNavigate, HOME)} title="Template" />
      {!error && <Loading label="Loading the template" />}
      {gone && <Say icon={SearchX} title="You cannot open this template" actions={<Button type="button" onClick={() => onNavigate(HOME)}>Go to Automations</Button>}>The vendor may have removed it. Or you cannot use a trusted connection to this vendor. An administrator can tell you which.</Say>}
      {error && !gone && <NotLoaded what="The template" onRetry={() => void refetch()} />}
    </div>
  );
}
