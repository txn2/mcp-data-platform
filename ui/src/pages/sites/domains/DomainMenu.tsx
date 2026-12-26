import { ArrowLeftRight, ArrowRight, Copy, Globe, Lock, RefreshCw, Star, Trash2 } from "lucide-react";

import { useSiteDone } from "@/api/sites/base";
import { useChangeDomain, type OwnDomain } from "@/api/sites/domains";
import { environmentOf, type Site } from "@/api/sites/site";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { copyText } from "@/lib/copyLink";
import { toast } from "@/lib/toast";
import { useAuthStore } from "@/stores/auth";
import { wordsOf } from "../words";
import type { DomainAsk } from "./ChangeDomain";
import { useLook } from "./CheckAgain";
import { sayRecord } from "./domainWords";

export interface MenuProps {
  site: Site;
  domain: OwnDomain;
  all: OwnDomain[];
  recordKnown: boolean;
  onAsk: (what: DomainAsk) => void;
}

const ONLY_OWNER = "Only the owner or an administrator can do this";

/** What it is among the domains of its environment. */
function roles({ domain: d, all, onAsk }: MenuProps, onServe: () => void): Action[] {
  const main = all.find((x) => x.primary && x.environment === d.environment && x !== d);
  if (d.primary) return [];
  const become: Action = { id: "main", label: "Set as main domain…", icon: Star, onSelect: () => onAsk("main") };
  if (d.mode === "redirect") return [become, { id: "serve", label: "Open the website instead of redirecting", icon: Globe, onSelect: onServe }];
  return main ? [become, { id: "redirect", label: "Redirect to the main domain…", hint: main.hostname, icon: ArrowRight, onSelect: () => onAsk("redirect") }] : [become];
}

/** Who can open it. A domain that redirects is as open as the one it leads to. */
function openness({ site, domain: d, onAsk }: MenuProps): Action[] {
  if (d.mode === "redirect") return [];
  if (d.public) return [{ id: "private", label: "Require sign-in…", icon: Lock, onSelect: () => onAsk("private") }];
  const waits = d.request?.status === "pending" ? "Waiting for approval" : undefined;
  return [{ id: "public", label: "Make public…", icon: Globe, reason: site.permissions.own ? waits : ONLY_OWNER, onSelect: () => onAsk("public") }];
}

function moving({ site, domain: d, all, onAsk }: MenuProps): Action[] {
  const elsewhere = site.environments.slice(1).some((e) => e.name !== d.environment);
  if (d.mode === "redirect" || !elsewhere) return [];
  const leads = d.primary && all.some((x) => x.mode === "redirect" && x.environment === d.environment);
  const reason = leads ? "Other domains redirect to it" : d.public && !site.permissions.own ? ONLY_OWNER : undefined;
  return [{ id: "move", label: "Move to another environment…", icon: ArrowLeftRight, reason, onSelect: () => onAsk("move") }];
}

function facts({ domain: d, recordKnown }: MenuProps, look: (host: string) => void): Action[] {
  const records = d.records ?? [];
  const known = recordKnown && records.length > 0;
  const copy: Action = { id: "record", label: records.length > 1 ? "Copy DNS records" : "Copy DNS record", icon: Copy, reason: known ? undefined : "The record is not set up in the settings", onSelect: () => copyText(records.map(sayRecord).join("\n"), "The record") };
  return d.state.works ? [{ id: "check", label: "Check again", icon: RefreshCw, onSelect: () => look(d.hostname) }, copy] : [copy];
}

export function DomainMenu(props: MenuProps) {
  const { site, domain: d, onAsk } = props;
  const admin = useAuthStore((s) => s.user?.is_admin ?? false);
  const done = useSiteDone(site.name);
  const change = useChangeDomain(site.name);
  const look = useLook(site.name);
  const serve = () => change.mutate({ host: d.hostname, mode: "serve" }, {
    onSuccess: ({ undo }) => done(`${d.hostname} now opens the website`, undo),
    onError: (e) => toast({ text: `${d.hostname} could not be changed. ${wordsOf(e)}` }),
  });
  const gated = Boolean(environmentOf(site, d.environment)?.requires_approval) && !admin;
  const remove: Action = { id: "remove", label: "Remove…", icon: Trash2, reason: gated ? `${d.environment} requires approval, so only an administrator can do this` : undefined, onSelect: () => onAsk("remove") };
  const groups = [roles(props, serve), [...openness(props), ...moving(props)], facts(props, look)].filter((g) => g.length > 0);
  return <ActionMenu label={`Actions for ${d.hostname}`} groups={groups} destructive={[remove]} />;
}
