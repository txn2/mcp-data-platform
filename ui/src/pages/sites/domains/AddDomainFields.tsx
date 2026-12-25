import { useFreeCheck, type Domain, type FreeCheck } from "@/api/sites/domains";
import { RadioField } from "@/components/ui/choice-field";
import { useDebounced } from "@/lib/useDebounced";
import { CheckedField } from "../CheckedField";
import { redirecting } from "./domainWords";

// The fields of a new domain, for the owner of a site (#3397) and for
// administrators (#3453).

export type Role = "redirect" | "serve" | "main";
export type Open = "sign_in" | "anyone";

/** What the server says of a typed domain, once the typing stops. */
export function useTypedDomain(typed: string, site?: string): FreeCheck | undefined {
  const settled = useDebounced(typed.trim(), 300);
  const { data } = useFreeCheck(settled, site);
  return settled === typed.trim() ? data : undefined;
}

/** The domain in what was typed, as the server reads it. */
export const hostOf = (typed: string, check?: FreeCheck) => check?.hostname ?? typed.trim();

/** A domain, or a pasted address of which the domain is taken. */
export function HostField({ value, onChange, check, error }: { value: string; onChange: (typed: string) => void; check?: FreeCheck; error?: string }) {
  const typed = value.trim();
  const refusal = check && !check.available ? (check.reason ?? "This domain cannot be used.") : "";
  return (
    <CheckedField label="Domain" required example="stores.example.com" missing="Type a domain." help="Use a domain that your organization owns." value={value} onChange={onChange} error={error} refusal={refusal}>
      <p role="status" className="text-muted-foreground wrap-anywhere empty:hidden">{check?.available && (check.hostname !== typed ? <>The domain is <b className="font-semibold text-foreground">{check.hostname}</b>.</> : "This domain can be added.")}</p>
    </CheckedField>
  );
}

/** What visitors find at the domain, where the environment has a main domain already. */
export function RoleField({ main, lead, value, onChange }: { main: Domain; /** Those that redirect to it today. */ lead: string[]; value: Role; onChange: (role: Role) => void }) {
  const become = `${lead.length > 0 ? `${redirecting(lead)} to this domain then. Visitors see an error there until the setup is finished. ` : ""}${main.hostname} still opens the website.`;
  return (
    <RadioField
      label="At this domain"
      required
      value={value}
      onChange={onChange}
      options={[
        { value: "redirect", label: "Redirect to the main domain", help: `Visitors go to ${main.hostname}. A link to a page still opens that page.` },
        { value: "serve", label: "Open the website here too", help: "The website has the same pages at both domains." },
        { value: "main", label: "Make this the main domain", help: become },
      ]}
    />
  );
}

export function OpenField({ environment, value, onChange, asks, reason }: { environment: string; value: Open; onChange: (open: Open) => void; /** An administrator decides first. */ asks: boolean; reason?: string }) {
  return (
    <RadioField
      label="Who can open it"
      required
      value={value}
      onChange={onChange}
      options={[
        { value: "sign_in", label: "People must sign in", help: "The domain can be made public later." },
        { value: "anyone", label: "Anyone can open it", help: asks ? `${environment} needs an approval for this. Until then, people must sign in.` : `Everyone on the internet can open ${environment} at this domain, without signing in.`, reason },
      ]}
    />
  );
}

/** How a role is sent. The first domain of an environment is its main one. */
export const roleBody = (role: Role, hasMain: boolean): { primary?: boolean; mode?: "serve" | "redirect" } => {
  if (!hasMain || role === "main") return { primary: true, mode: "serve" };
  return { primary: false, mode: role };
};
