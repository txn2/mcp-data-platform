import { useMemo } from "react";
import { KeyRound, Users, Workflow } from "lucide-react";

import { useBotChecks } from "@/api/admin/hooks/botCheck";
import { findCandidates, findPrincipals } from "@/api/automations/endpoints";
import { useNameCheck } from "@/api/automations/list";
import { ListField } from "@/components/ui/choice-field";
import { PickManyField, PickOneField } from "@/components/ui/picker";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/text-field";
import { useDebounced } from "@/lib/useDebounced";
import type { PickItem, PickSource } from "@/lib/picker";
import { plural, sayWhen } from "@/lib/values";
import { titleOf } from "../words";
import { EVERYONE, slugOf } from "./endpointWords";

// The questions about an endpoint, for a new one and for one that is changed.

/** Why the address cannot be used, asked while it is typed. */
function useTaken(name: string, automation: string, was: string | undefined): string {
  const asked = useDebounced(name, 250);
  const { data } = useNameCheck("/endpoints/name-available", { name: asked, automation }, asked !== "" && asked !== was);
  if (asked !== name || name === was || data?.available !== false) return "";
  return data.reason ?? "Another endpoint has this address. Enter another name.";
}

/** The last part of the address. */
export function AddressField({ value, onChange, automation, was, suggested, prefix = "/endpoints/", error }: { value: string; onChange: (v: string) => void; automation: string; was?: string; suggested?: string; prefix?: string; error?: string }) {
  const name = slugOf(value);
  const taken = useTaken(name, automation, was);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <TextField label="Address" required prefix={prefix} max={63} missing="Enter the last part of the address." help="Small letters, numbers, - and _." value={value} onChange={onChange} check={() => (name ? "" : "Use at least one letter or number.")} error={taken || error} />
      {name && name !== value && <p className="text-xs text-muted-foreground">It becomes <span className="font-mono wrap-anywhere">{name}</span>.</p>}
      {!value.trim() && suggested && <div><Button type="button" variant="link" wrap className="px-0" onClick={() => onChange(suggested)}>Use {suggested}</Button></div>}
    </div>
  );
}

const answering: PickSource = {
  word: ["automation", "automations"],
  placeholder: "Search automations",
  search: async (text, signal) => {
    const { items, total } = await findCandidates(text, signal);
    return {
      total,
      items: items.map((a) => ({ id: a.id, name: titleOf(a), detail: a.endpoints > 0 ? `It has ${plural(a.endpoints, "endpoint")}` : undefined, group: a.can_answer ? "Can answer requests" : "Cannot answer requests", icon: Workflow, reason: a.reason })),
    };
  },
};

export function AnsweringField({ value, onChange }: { value: PickItem | null; onChange: (item: PickItem | null) => void }) {
  return <PickOneField label="Automation" required missing="Select an automation." help="Its code must contain an answer to requests. An assistant can add one." source={answering} value={value?.id ?? null} known={value ? [value] : undefined} onChange={(_, item) => onChange(item)} />;
}

const ALL: PickItem = { id: EVERYONE, name: "Everyone who is signed in, and all API keys", group: "All", icon: Users };

/** An entry the endpoint has, for which nothing is known but its name. */
const known = (caller: string): PickItem => {
  if (caller === EVERYONE) return ALL;
  const [kind, ...name] = caller.split(":");
  return { id: caller, name: name.join(":"), icon: kind === "persona" ? Users : KeyRound, ...(kind === "deleted_key" && { trouble: "was deleted and no longer works" }) };
};

export function CallersField({ automation, value, onChange, help, all }: { automation: string; value: string[]; onChange: (v: string[]) => void; help?: string; /** Whether everyone is one of the choices. */ all?: boolean }) {
  const source = useMemo<PickSource>(
    () => ({
      word: ["persona or API key", "personas and API keys"],
      placeholder: "Search personas and API keys",
      search: async (text, signal) => {
        const { items, total } = await findPrincipals(automation, text, signal);
        const found = items.map((p): PickItem => {
          const key = p.principal_kind === "api_key";
          return { id: `${p.principal_kind}:${p.principal}`, name: p.display_name || p.principal, group: key ? "API keys" : "Personas", icon: key ? KeyRound : Users, detail: key ? (p.last_used_at ? `Used ${sayWhen(new Date(p.last_used_at))}` : "Never used") : "Everyone with this persona" };
        });
        return { items: all && !text ? [ALL, ...found] : found, total: total + (all && !text ? 1 : 0) };
      },
    }),
    [automation, all],
  );
  return (
    <PickManyField
      label="Personas and API keys"
      help={help}
      source={source}
      max={50}
      value={value}
      known={value.map(known)}
      onChange={onChange}
      error={value.length > 1 && value.includes(EVERYONE) ? "“Everyone” includes all others. Remove the others, or remove “Everyone”." : undefined}
    />
  );
}

const PROVIDER: Record<string, string> = { turnstile: "Cloudflare Turnstile", hcaptcha: "hCaptcha", pow: "a calculation in the browser" };

export function BotCheckField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { data } = useBotChecks();
  const checks = data?.checks.filter((c) => c.usable || c.name === value) ?? [];
  const options = checks.map((c) => ({ value: c.name, label: PROVIDER[c.provider] ? `${c.name}: ${PROVIDER[c.provider]}` : c.name }));
  return <ListField label="Bot check" required help={data && checks.length === 0 ? "No bot check is set up. Add one in Settings, Bot protection." : "An administrator sets them up in Settings, Bot protection."} value={value || null} onChange={onChange} options={value && !checks.some((c) => c.name === value) ? [{ value, label: value }, ...options] : options} />;
}

