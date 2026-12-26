import { ArrowLeft, BookOpen, Download, ExternalLink, Play } from "lucide-react";

import { ofPortal, useOperations, type OperationDetail } from "@/api/apis/operations";
import { PageHeader } from "@/components/patterns/PageHeader";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Say } from "@/components/ui/say";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { OperationsView } from "../operations/OperationsView";
import { useOperationsAddress } from "../operations/useOperationsAddress";
import { operationPath, REFERENCE } from "./address";
import { HowToStart } from "./HowToStart";
import { portalUse } from "./portalUse";

const DOCS = "/api/v1/admin/docs";
const HEADINGS = { everyone: "For everyone", link: "For people with a link", administrators: "For administrators" };

function whoCalls({ for: who, callback }: OperationDetail): string {
  if (callback) return "the sign-in service that redirects people to the portal";
  if (who === "link") return "anyone with the link";
  return who === "administrators" ? "administrators" : "everyone who is signed in";
}

const TryInApis = ({ go }: { go: (path: string) => void }) => (
  <Button asChild variant="outline"><a href={inBase("/apis")} onClick={openHere(() => go("/apis"))}><Play aria-hidden />Try it in APIs</a></Button>
);

const nameIn = (path: string) => {
  const name = path.slice(REFERENCE.length + 1);
  return name ? decodeURIComponent(name) : "";
};

interface Props {
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

/** The operations of the portal itself, for people who write programs against it (#3460). */
export function ApiReferencePage({ currentPath, onNavigate }: Props) {
  const [, route = "", search = ""] = /^([^?#]*)\??([^#]*)/.exec(currentPath) ?? [];
  const name = nameIn(route);
  const starts = !name && new URLSearchParams(search).has("start");
  const at = useOperationsAddress(currentPath, onNavigate, {
    op: name ? { id: name, spec: "" } : null,
    to: (one, query) => {
      query.delete("start");
      return one ? operationPath(one.id, query.toString()) : `${REFERENCE}${query.size > 0 ? `?${query}` : ""}`;
    },
  });
  const all = useOperations(ofPortal, { q: "", does: "" });
  const none = all.data?.all === 0;
  const start = new URLSearchParams(search);
  start.set("start", "");
  const startPath = `${REFERENCE}?${start}`;
  const link = (
    <Button asChild variant="link" className="justify-self-start px-0"><a href={inBase(startPath)} aria-current={name ? undefined : "true"} onClick={openHere(() => onNavigate(startPath))}><BookOpen aria-hidden />Get started</a></Button>
  );
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3.5">
      <PageHeader
        title="API reference"
        subtitle="Use the API of this portal in your own programs."
        actions={<ActionMenu label="More actions" groups={[[
          { id: "json", label: "Download API description", hint: "JSON, for tools that read Swagger 2.0", icon: Download, onSelect: download },
          { id: "swagger", label: "Open in Swagger UI", hint: "In a new tab", icon: ExternalLink, onSelect: () => window.open(`${DOCS}/index.html`, "_blank", "noopener,noreferrer") },
        ]]} />}
      />
      {none
        ? <Say icon={BookOpen} title="No operations available">This version has a problem. Contact the server administrator.</Say>
        : (
          <>
            <div className={cn("lg:hidden", !starts && "hidden")}><Button asChild variant="link" className="px-0"><a href={at.listHref} onClick={openHere(() => at.onAll())}><ArrowLeft aria-hidden />Operations</a></Button></div>
            <OperationsView
              source={ofPortal} at={at} example="keys" vendor={false} headings={HEADINGS} lead={link}
              start={<HowToStart go={onNavigate} />} phoneStart={starts} onNavigate={onNavigate}
              gone="This version of the portal does not contain it. It may have been renamed."
              use={portalUse} about={(op) => <span>Available to: {whoCalls(op)}</span>}
              instead={(op) => (op.try === "apis" ? <TryInApis go={onNavigate} /> : undefined)}
            />
          </>
        )}
    </div>
  );
}

function download() {
  const link = document.createElement("a");
  link.href = `${DOCS}/doc.json`;
  link.download = "portal-api.json";
  link.click();
}
