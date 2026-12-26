import { Copy, Download, ExternalLink, RefreshCw, Settings, Trash2 } from "lucide-react";

import { everyMatch, type AnyDomain, type useAnyDomains } from "@/api/sites/domains";
import type { Action } from "@/components/ui/action-menu";
import type { ListRow } from "@/components/ui/list";
import { copyText } from "@/lib/copyLink";
import { saveBlob } from "@/lib/download";
import { inBase } from "@/lib/inApp";
import type { ListState } from "@/lib/list";
import { toast } from "@/lib/toast";
import type { OpenRow } from "@/lib/useListAddress";
import { plural, sayCount } from "@/lib/values";
import { csvOf } from "../csv";
import { DomainStatus } from "../domains/DomainStatus";
import { sayRecord } from "../domains/domainWords";
import { wordsOf, type Navigate } from "../words";
import { columns } from "./columns";
import { NOUNS, OPEN_WORDS, SETTINGS, sayRole, sayServes, whereOf } from "./words";

const visit = (d: AnyDomain): Action[] => [{ id: "visit", label: "Open it in a new tab", icon: ExternalLink, onSelect: () => void window.open(`https://${d.hostname}`, "_blank", "noopener") }];

export interface RowDoing {
  onNavigate: Navigate;
  onRemove: (d: AnyDomain) => void;
  look: (host: string) => void;
  open: OpenRow;
}

/** A domain opens beside the list. */
export function domainRow(d: AnyDomain, { onNavigate, onRemove, look, open }: RowDoing): ListRow {
  const home = whereOf(d);
  const records = d.records ?? [];
  const status = d.state ? [<DomainStatus key="s" state={d.state} short />] : [];
  return {
    id: d.hostname, name: d.hostname, href: open.href(d.hostname), onOpen: () => open.onOpen(d.hostname),
    line: [...status, sayServes(d), OPEN_WORDS[d.access]],
    actions: [
      [
        ...(d.state?.works ? visit(d) : []),
        { id: "check", label: "Check again", icon: RefreshCw, onSelect: () => look(d.hostname) },
        { id: "record", label: records.length > 1 ? "Copy the DNS records" : "Copy the DNS record", icon: Copy, reason: records.length ? undefined : "It is not in the settings yet", onSelect: () => copyText(records.map(sayRecord).join("\n"), "The record") },
      ],
      [{ id: "home", label: home.label, icon: home.icon, onSelect: () => onNavigate(home.to) }],
    ],
    destructive: [{ id: "remove", label: "Remove…", icon: Trash2, onSelect: () => onRemove(d) }],
  };
}

/** An address that a site has by itself opens the site: there is nothing to set up. */
export function addressRow(d: AnyDomain, onNavigate: Navigate): ListRow {
  const home = whereOf(d, true);
  return {
    id: d.hostname, name: d.hostname, href: inBase(home.to), onOpen: () => onNavigate(home.to), line: [sayServes(d), sayRole(d)],
    actions: [[...visit(d), { id: "copy", label: "Copy the address", icon: Copy, onSelect: () => copyText(d.hostname, "The address") }], [{ id: "home", label: home.label, icon: home.icon, onSelect: () => onNavigate(home.to) }]],
  };
}

/** What is done with every row that matches, and not only with this page. */
export function wholeList(list: ReturnType<typeof useAnyDomains>, state: ListState, addresses: boolean, onNavigate: Navigate): Action[][] {
  const failed = (what: string) => (e: unknown) => toast({ text: `${what} ${wordsOf(e)}` });
  const copyAll = () => void everyMatch(state, addresses).then((all) => copyText(all.map((d) => d.hostname).join("\n"), "The list", `${plural(all.length, "name")} copied`), failed("The names could not be read."));
  const download = () => void everyMatch(state, addresses).then((all) => {
    const cells = columns(addresses, list.nameOf);
    const rows = all.map((d) => [d.hostname, ...cells.map((c) => (c.id === "added" ? (d.added_at ?? "") : c.text(d)))]);
    saveBlob(new Blob([csvOf([[addresses ? "Address" : "Domain", ...cells.map((c) => c.label)], ...rows])], { type: "text/csv" }), addresses ? "site-addresses.csv" : "domains.csv");
  }, failed("The list could not be downloaded."));
  const reason = list.total === 0 ? "The list is empty" : undefined;
  return [[
    { id: "names", label: list.total === 1 ? "Copy its name" : `Copy these ${sayCount(list.total)} names`, hint: "One on each line, for example for the rules of your network", icon: Copy, reason, onSelect: copyAll },
    { id: "csv", label: `Download ${plural(list.total, ...NOUNS[addresses ? "addresses" : "all"])}`, hint: "All that match, not only this page", icon: Download, reason, onSelect: download },
    { id: "settings", label: "Settings for sites", hint: "The DNS record and the addresses of this portal", icon: Settings, onSelect: () => onNavigate(SETTINGS) },
  ]];
}
