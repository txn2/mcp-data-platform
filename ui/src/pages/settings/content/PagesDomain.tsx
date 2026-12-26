import { useDomainCheck, useLookUpDomain } from "@/api/admin/hooks/siteChecks";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/text-field";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { Said } from "../section/Said";
import { Texts } from "../section/Texts";
import { bareHost, ipProblem, isHost } from "./hosts";

const PAUSE_MS = 700;
export const MOST_ADDRESSES = 16;

const isDomain = (text: string) => isHost(text) && !/[*:]/.test(text) && ipProblem(text) !== "";
// A name copied from a DNS record ends with a dot.
const bareName = (text: string) => bareHost(text).replace(/\.$/, "");
const targetProblem = (text: string) => (isDomain(bareName(text)) ? "" : "Enter a host name, such as edge.example.net. Add IP addresses to the list below.");
const domainProblem = (text: string) => (isDomain(bareHost(text)) ? "" : "Enter a domain, such as pages.example.net.");

interface FieldOf<V> {
  label: string;
  value: V;
  onChange: (value: V) => void;
}

/** Where every site gets its address, looked up while it is typed. */
export function PagesDomain(field: FieldOf<string>) {
  const domain = useDebounced(bareHost(field.value), PAUSE_MS);
  const check = useDomainCheck(domain, isDomain(domain));
  const held = check.data?.state === "holds_portal" ? check.data.says : "";
  return (
    <>
      <div onBlur={() => { if (bareHost(field.value) !== field.value) field.onChange(bareHost(field.value)); }}>
        <TextField
          {...field}
          max={253}
          example="pages.example.net"
          check={(v) => domainProblem(v) || (domain === bareHost(v) ? held : "")}
          help={`Each site gets an address under this domain, such as shop.${isDomain(domain) ? domain : "pages.example.net"}. Use a domain that is not used for anything else, so that site pages cannot read portal sign-in cookies. Without a domain, sites have no address of their own and application pages cannot be opened.`}
        />
      </div>
      <div role="status">{isDomain(domain) && <Leads check={check} />}</div>
    </>
  );
}

function Leads({ check }: { check: ReturnType<typeof useDomainCheck> }) {
  if (check.isError) return <span className="text-muted-foreground">{check.error.message} <Button type="button" variant="link" className="px-1" onClick={() => void check.refetch()}>Try again</Button></span>;
  if (!check.data) return <span className="text-muted-foreground">Checking the domain…</span>;
  const { state, says } = check.data;
  if (state === "here") return <Said ok>{says}</Said>;
  if (state === "holds_portal") return <Said>{says}</Said>;
  return (
    <>
      {state === "unconfirmed" ? <span className="text-muted-foreground">{says}</span> : <Said>{says}</Said>}
      <p className="text-xs text-muted-foreground">
        {state !== "unconfirmed" && "Sites cannot be opened there until the domain points to this portal. "}
        <Button type="button" variant="link" className="px-0" busy={check.isFetching && "Checking…"} onClick={() => void check.refetch()}>Check again</Button>
      </p>
    </>
  );
}

/** The name in the CNAME record of a site's domain, so that a move changes one record instead of every domain's. */
export function PointsToName(field: FieldOf<string>) {
  return (
    <div onBlur={() => { if (bareName(field.value) !== field.value) field.onChange(bareName(field.value)); }}>
      <TextField
        {...field}
        max={253}
        example="edge.example.net"
        check={targetProblem}
        help="People who add a custom domain, such as www.example.com, create a CNAME record with this name. A root domain, such as example.com, cannot use a CNAME record and uses the IP addresses below."
      />
    </div>
  );
}

/** What the domains of sites are compared with, and what the instructions name. */
export function PointsTo({ domain, ...field }: FieldOf<string[]> & { domain: string }) {
  const lookUp = useLookUpDomain();
  const find = async () => {
    try {
      const { addresses } = await lookUp.mutateAsync(bareHost(domain));
      const added = addresses.filter((a) => !field.value.includes(a));
      if (addresses.length === 0) toast({ text: "The pages domain has no address yet. Enter the IP addresses yourself" });
      else if (added.length === 0) toast({ text: "All addresses are already in the list" });
      else if (field.value.length + added.length > MOST_ADDRESSES) toast({ text: `The list is full. The limit is ${MOST_ADDRESSES} addresses.` });
      else {
        field.onChange([...field.value, ...added]);
        toast({ text: `${plural(added.length, "address", "addresses")} added` });
      }
    } catch {
      toast({ text: "The addresses could not be looked up. Enter them yourself." });
    }
  };
  return (
    <>
      <Texts
        {...field}
        one="address"
        many="addresses"
        max={MOST_ADDRESSES}
        placeholder="203.0.113.10"
        check={ipProblem}
        help="Used to check whether a custom domain points to the right place. You can also use them in the instructions below."
      />
      <div><Button type="button" variant="link" className="px-0" busy={lookUp.isPending && "Looking up addresses…"} reason={isDomain(bareHost(domain)) ? undefined : "Enter the pages domain first"} onClick={() => void find()}>Get addresses from the pages domain</Button></div>
    </>
  );
}
