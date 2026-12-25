import { KeyRound, Plug, ShieldCheck, Webhook, type LucideIcon } from "lucide-react";

import { useBotChecks } from "@/api/admin/hooks/botCheck";
import { useSecrets } from "@/api/admin/hooks/secrets";
import { useWebhookSources } from "@/api/admin/hooks/webhookList";
import type { Bundle, NameGroup } from "@/api/applications/bundle";
import { useProjectConnections } from "@/api/portal/hooks/linkCandidates";
import type { PickSource } from "@/lib/picker";

// The names a file has from the other portal, and what this one has for them.

export const GROUPS: Record<NameGroup, { title: string; one: string; many: string; icon: LucideIcon }> = {
  connections: { title: "Connections", one: "connection", many: "connections", icon: Plug },
  secrets: { title: "Secrets", one: "secret", many: "secrets", icon: KeyRound },
  sources: { title: "Webhook sources", one: "webhook source", many: "webhook sources", icon: Webhook },
  bot_checks: { title: "Bot checks", one: "bot check", many: "bot checks", icon: ShieldCheck },
};

export type NamesHere = Record<NameGroup, { names: string[]; source: PickSource }>;

interface Read {
  data?: string[];
  isError: boolean;
  refetch: () => unknown;
}

const hereOf = (group: NameGroup, { data, isError, refetch }: Read) => ({
  names: data ?? [],
  source: {
    word: [GROUPS[group].one, GROUPS[group].many], placeholder: `Search ${GROUPS[group].many}`, loading: !data && !isError, failed: isError, onRetry: () => void refetch(),
    items: data?.map((name) => ({ id: name, name, icon: GROUPS[group].icon })), whenEmpty: `This portal has no ${GROUPS[group].one} yet. Add one first, then import the file.`,
  } satisfies PickSource,
});

const named = <T,>(read: { data?: T; isError: boolean; refetch: () => unknown }, names: (data: T) => string[]): Read => ({ data: read.data && names(read.data), isError: read.isError, refetch: read.refetch });

export function useNamesHere(): NamesHere {
  const [connections, secrets, sources, checks] = [useProjectConnections(), useSecrets(), useWebhookSources(), useBotChecks()];
  return {
    connections: hereOf("connections", named(connections, (d) => d)),
    secrets: hereOf("secrets", named(secrets, (d) => d.secrets.map((s) => s.name))),
    sources: hereOf("sources", named(sources, (d) => d.sources.map((s) => s.name))),
    bot_checks: hereOf("bot_checks", named(checks, (d) => d.checks.map((s) => s.name))),
  };
}

export const namesOf = (bundle: Bundle) => (Object.keys(GROUPS) as NameGroup[]).map((group) => ({ group, names: bundle.names?.[group] ?? [] })).filter((g) => g.names.length > 0);
/** Every name with what was chosen for it, or what has the same name here. */
export const chosenFor = (group: NameGroup, name: string, chosen: Record<string, string>, here: NamesHere): string | null => chosen[name] ?? (here[group].names.includes(name) ? name : null);
