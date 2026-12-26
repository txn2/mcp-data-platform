import type { ReactNode } from "react";
import { ArrowRight } from "lucide-react";

import type { RequestPage, RequestType } from "@/api/portal/hooks/requests";
import { CodeBlock } from "@/components/ui/code";
import { DocumentCard } from "@/components/ui/document-parts";
import { CallSubject, Similar } from "./CallSubject";
import { CodeSubject } from "./CodeSubject";
import { FileSubject } from "./FileSubject";
import { PlanSubject } from "./PlanSubject";
import { ReleaseSubject } from "./ReleaseSubject";

/** What is asked for, to look at before saying yes. */
export function Subject({ page }: { page: RequestPage }) {
  switch (page.type) {
    case "call": return <><CallSubject page={page} /><Similar page={page} /></>;
    case "plan": return <PlanSubject page={page} />;
    case "file": return <FileSubject page={page} />;
    case "handler_version":
    case "form": return <CodeSubject page={page} />;
    case "site_release": return <ReleaseSubject page={page} />;
    case "site_folder": return <Folders page={page} />;
    default: return <Move page={page} />;
  }
}

/** A folder in Resources, as people name it: "Marketing/photos-2026". */
const folderName = (reference: string) => reference.replace(/^[a-z]+:/, "");

function Folders({ page }: { page: RequestPage }) {
  const { folders = [] } = page.facts;
  if (folders.length === 0) return page.request.rendering ? <CodeBlock title="Which folder is shown" text={page.request.rendering} /> : null;
  return (
    <DocumentCard title="Which folder is shown">
      <ul>
        {folders.map((f) => (
          <li key={f.path} className="flex items-center gap-3 border-b py-2 last:border-b-0">
            <span className="min-w-0 flex-1 wrap-anywhere"><b className="block font-semibold">{f.path}</b><span className="text-xs text-muted-foreground">now {f.now ? folderName(f.now) : "nothing"}</span></span>
            <ArrowRight aria-hidden className="size-4 shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1 wrap-anywhere"><span className="sr-only">then </span>{f.to ? folderName(f.to) : "nothing"}</span>
          </li>
        ))}
      </ul>
    </DocumentCard>
  );
}

type Side = [label: string, says: ReactNode];
const host = (address = "") => address.replace(/^https?:\/\//, "").split("/")[0]!;

/** What is so today, and what it would become. */
const MOVES: Partial<Record<RequestType, (p: RequestPage, now: string) => [Side, Side]>> = {
  site_public: (p, now) => [[now, "People with access open it, after signing in"], ["Then", `Anyone opens ${p.facts.now.hosts?.join(" and ") || p.request.target}. The address of the site in the portal still asks for a sign-in`]],
  site_redirect: (p) => [["From", p.facts.now.hosts?.join(" and ") || p.request.site_name], ["To", p.facts.to]],
  site_application: (p, now) => [[now, "People with an account here and access to the site"], ["Then", `Everyone whom ${host(p.facts.to) || "the application"} signs in`]],
  application_identity: (p, now) => [[now, p.facts.now.value ? host(p.facts.now.value) : "This portal"], ["Then", p.facts.to]],
  application_release: (p, now) => [[now, p.facts.now.version ? `Version ${p.facts.now.version}` : "Nothing"], ["Then", `Version ${p.request.version}`]],
  rename: (p, now) => [[now, p.facts.now.value], ["Then", p.facts.to]],
};

function Move({ page }: { page: RequestPage }) {
  const sides = MOVES[page.type]?.(page, page.status === "pending" ? "Now" : "Today");
  // What is there today says nothing of what was there when it was asked.
  if (!sides || page.facts.done) return null;
  return (
    <DocumentCard title="What changes">
      <div className="grid items-center gap-3 md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]">
        <Box side={sides[0]} />
        <ArrowRight aria-hidden className="size-4.5 text-muted-foreground max-md:rotate-90 max-md:justify-self-center" />
        <Box side={sides[1]} />
      </div>
    </DocumentCard>
  );
}

const Box = ({ side: [label, says] }: { side: Side }) => (
  <div className="rounded-md border p-2.5 wrap-anywhere"><span className="block text-xs text-muted-foreground">{label}</span>{says}</div>
);
