import { ArrowUpRight, Ban, Copy, ExternalLink, Link2, List, Play, Settings } from "lucide-react";

import type { EndpointNumbers } from "@/api/automations/endpoints";
import { PageHeader } from "@/components/patterns/PageHeader";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { ItemLink } from "@/components/ui/values";
import { goBack } from "@/lib/goBack";
import { copyLink, copyText } from "@/lib/copyLink";
import type { Switchable } from "../parts/useOnOff";
import { ADMIN, ENDPOINTS_PAGE, linkTo, toAutomation } from "../routes";
import { inText, type Navigate, titleOf } from "../words";
import { addressOf } from "./endpointWords";
import { Open, switchable } from "./rowOf";

interface HeadProps {
  of: EndpointNumbers;
  nameOf: (email: string) => string;
  turn: (list: Switchable[], on: boolean) => void;
  period: string;
  onSettings: () => void;
  onNavigate: Navigate;
}

const eventsOf = (name: string) => `/admin/audit/events?${new URLSearchParams({ "f.tool": `endpoint:${name}` })}`;

/** Which address it is, whether it is on, and what can be done with it. */
export function EndpointHead({ of: { endpoint: e }, nameOf, turn, period, onSettings, onNavigate }: HeadProps) {
  const automation = toAutomation(e.automation.id, undefined, ADMIN);
  const more: Action[][] = [
    [
      ...(e.form ? [{ id: "form", label: "Open the form", icon: ExternalLink, onSelect: () => window.open(e.url, "_blank", "noopener") }] : []),
      { id: "automation", label: "Open the automation", icon: ArrowUpRight, onSelect: () => onNavigate(automation) },
      { id: "events", label: "Show the requests in the audit log", icon: List, onSelect: () => onNavigate(eventsOf(e.name)) },
      { id: "link", label: "Copy a link to this page", icon: Link2, onSelect: () => copyLink(window.location.href) },
    ],
  ];
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <PageHeader
        backLabel="Endpoints"
        onBack={() => goBack(onNavigate, ENDPOINTS_PAGE)}
        title={<span className="font-mono">{addressOf(e)}</span>}
        subtitle={
          <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <Status word={e.enabled ? "On" : "Off"} tone={e.enabled ? "ok" : "off"} />
            <Open access={e.access} />
            <span>Runs <ItemLink name={titleOf(e.automation)} href={linkTo(automation)} onOpen={() => onNavigate(automation)} /> by {inText(nameOf(e.automation.owner))}</span>
          </span>
        }
        actions={
          <>
            {e.enabled ? <Button type="button" variant="outline" onClick={() => turn([switchable(e, period)], false)}><Ban aria-hidden />Turn off…</Button> : <Button type="button" onClick={() => turn([switchable(e, period)], true)}><Play aria-hidden />Turn on</Button>}
            <Button type="button" variant="outline" onClick={onSettings}><Settings aria-hidden />Settings</Button>
            <ActionMenu label="More actions for this endpoint" groups={more} />
          </>
        }
      />
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span className="text-muted-foreground">{e.methods.join(", ")}</span>
        <span className="min-w-0 font-mono text-code wrap-anywhere">{e.url}</span>
        <Button type="button" variant="outline" onClick={() => copyText(e.url, "The address")}><Copy aria-hidden />Copy address</Button>
      </div>
    </div>
  );
}
