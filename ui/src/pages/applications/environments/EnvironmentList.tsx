import { Copy } from "lucide-react";

import { MethodBadge } from "@/components/patterns/MethodBadge";
import { Button, IconButton } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { ItemLink } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import type { AppPage } from "../page/asks";

interface Props extends AppPage {
  environment: string;
  what: "endpoints" | "automations";
  onClose: () => void;
}

function Endpoints({ detail, environment }: Pick<Props, "detail" | "environment">) {
  return (
    <ul className="divide-y">
      {(detail.endpoints?.[environment] ?? []).map((e) => (
        <li key={`${e.name}${e.path}`} className="grid gap-1 py-2">
          <span className="flex flex-wrap items-center gap-1.5">{e.methods.map((m) => <MethodBadge key={m} method={m} />)}<span className="text-xs text-muted-foreground">{e.script}</span></span>
          {e.urls.map((url) => (
            <span key={url} className="flex items-start gap-1">
              <span className="min-w-0 flex-1 font-mono text-code wrap-anywhere">{url}</span>
              <IconButton type="button" variant="ghost" label={`Copy ${url}`} onClick={() => copyText(url, "The address")}><Copy aria-hidden /></IconButton>
            </span>
          ))}
        </li>
      ))}
    </ul>
  );
}

function Automations({ detail, environment, go }: Pick<Props, "detail" | "environment" | "go">) {
  return (
    <ul className="divide-y">
      {(detail.script_parts ?? []).filter((s) => s.pinned[environment]).map((s) => {
        const to = `/automations/${encodeURIComponent(s.id)}`;
        return (
          <li key={s.id} className="flex flex-wrap items-baseline justify-between gap-x-3 py-2">
            <span className="min-w-0"><ItemLink name={s.name || "An automation"} href={inBase(to)} onOpen={() => go(to)} /></span>
            <span className="text-xs text-muted-foreground">Version {s.pinned[environment]}{s.reason ? `. ${s.reason}` : ""}</span>
          </li>
        );
      })}
    </ul>
  );
}

/** What stands behind a number on the card of an environment. */
export function EnvironmentList({ what, environment, onClose, ...page }: Props) {
  const endpoints = what === "endpoints";
  return (
    <Sheet
      open
      title={`${endpoints ? "Endpoints" : "Automations"} in ${environment}`}
      about={endpoints ? "Addresses that people and other systems call" : "The versions that run there"}
      onClose={onClose}
      dirty={false}
      startAt="title"
      footer={<Button type="button" variant="outline" onClick={onClose}>Close</Button>}
    >
      {endpoints ? <Endpoints detail={page.detail} environment={environment} /> : <Automations detail={page.detail} environment={environment} go={page.go} />}
    </Sheet>
  );
}
