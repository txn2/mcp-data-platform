import { useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { useDNSPreview, type DNSPreviewBody } from "@/api/admin/hooks";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { useDebounced } from "@/lib/useDebounced";

// The DNS side of Admin > Settings > Sites: the DNS instructions with their
// placeholders and a preview filled in for a hostname (#3045, #3136), and the
// Domain addresses site domains point at (#3137).

const IPV4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;
const IPV6 = /^[0-9a-f:.]+$/i;

/** addressProblem is a Domain address row's error, "" for an address or an empty row. The server checks again. */
export function addressProblem(value: string): string {
  const v = value.trim();
  if (!v || IPV4.test(v)) return "";
  if (v.includes(":") && IPV6.test(v) && (v.match(/::/g) ?? []).length <= 1) return "";
  return "Enter an IP address, not a hostname.";
}

/** savedAddresses is the rows a save sends: each address once, blank rows left out. */
export function savedAddresses(rows: string[]): string[] {
  return [...new Set(rows.map((r) => r.trim()).filter(Boolean))];
}

const PLACEHOLDERS: [string, string][] = [
  ["{{domain}}", "The domain being added, such as shop.example.com"],
  ["{{zone}}", "Its registrable domain, such as example.com"],
  ["{{name}}", "The record name in that zone: shop, or @ for the zone itself"],
  ["{{www}}", "The www name: www.shop.example.com"],
  ["{{address4}} {{address6}}", "The first saved Domain address of each kind"],
];

type DNSView = "write" | "preview";

// DNSField is the DNS instructions, written as Markdown and previewed filled
// in for a hostname as the people who add a domain read them.
export function DNSField({ value, onChange, addresses }: { value: string; onChange: (v: string) => void; addresses: string[] }) {
  const [view, setView] = useState<DNSView>("write");
  return (
    <div className="space-y-1" data-testid="dns-instructions">
      <div className="flex items-end justify-between gap-2">
        <label htmlFor="dns-instructions" className="block text-xs font-medium">
          DNS instructions
        </label>
        <SegmentedControl<DNSView>
          label="DNS instructions view"
          value={view}
          onChange={setView}
          options={[
            { value: "write", label: "Write", text: "Write" },
            { value: "preview", label: "Preview", text: "Preview" },
          ]}
        />
      </div>
      {view === "write" ? (
        <Textarea id="dns-instructions" rows={7} className="font-mono" value={value} onChange={(e) => onChange(e.target.value)} />
      ) : (
        <DNSPreview text={value} addresses={addresses} />
      )}
      <p className="text-xs text-muted-foreground">
        Shown to people who manage a site, and to their AI assistants, when they add a domain. Say which record to create for a subdomain
        (www.example.com) and for a bare domain (example.com, where many DNS providers do not allow a CNAME), and who to contact. Do not put
        secrets here.
      </p>
      <Placeholders />
    </div>
  );
}

function Placeholders() {
  return (
    <table className="w-full text-xs" aria-label="Placeholders">
      <tbody>
        {PLACEHOLDERS.map(([name, means]) => (
          <tr key={name} className="border-t">
            <td className="py-1 pr-3 font-mono whitespace-nowrap">{name}</td>
            <td className="py-1 text-muted-foreground">{means}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

// DNSPreview is the unsaved text filled in for a hostname the administrator
// types, by the same server code that fills it for people adding a domain.
function DNSPreview({ text, addresses }: { text: string; addresses: string[] }) {
  const [host, setHost] = useState("shop.example.com");
  // Debounced as a string: a new object each render would never settle.
  const settled = useDebounced(JSON.stringify({ hostname: host.trim(), text, domain_addresses: addresses }), 300);
  const body = useMemo(() => JSON.parse(settled) as DNSPreviewBody, [settled]);
  const preview = useDNSPreview(body, !!text.trim());
  const shown = preview.data?.dns_instructions;
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2">
        <label htmlFor="dns-preview-host" className="text-xs whitespace-nowrap text-muted-foreground">
          Preview for
        </label>
        <Input id="dns-preview-host" className="h-8 font-mono text-sm" value={host} onChange={(e) => setHost(e.target.value)} />
      </div>
      <div className="min-h-40 rounded-md border px-3 py-2" data-testid="dns-preview">
        {!text.trim() ? (
          <p className="text-sm italic text-muted-foreground">Nothing to preview</p>
        ) : preview.error ? (
          <p className="text-sm text-destructive">{preview.error.message}</p>
        ) : shown ? (
          <MarkdownRenderer content={shown} bare />
        ) : (
          <p className="text-sm text-muted-foreground">Loading…</p>
        )}
      </div>
    </div>
  );
}

// DomainAddressesField is the IPv4 and IPv6 addresses site domains point at,
// one a row.
export function DomainAddressesField({ rows, onChange }: { rows: string[]; onChange: (rows: string[]) => void }) {
  const set = (i: number, v: string) => onChange(rows.map((r, j) => (j === i ? v : r)));
  return (
    <div className="space-y-2 border-t pt-4" data-testid="domain-addresses">
      <p className="text-sm font-medium" id="domain-addresses-label">
        Domain addresses
      </p>
      <p className="text-xs text-muted-foreground">
        The IPv4 and IPv6 addresses site domains point at. The certificate check compares a domain that is not served with these, and the DNS
        instructions can name them. Leave empty if domains point at different addresses: no comparison is made.
      </p>
      {rows.map((r, i) => {
        const problem = addressProblem(r);
        return (
          <div key={i} className="space-y-1">
            <div className="flex items-center gap-2">
              <Input
                aria-label={`Domain address ${i + 1}`}
                aria-invalid={!!problem}
                className="font-mono"
                placeholder="198.51.100.20"
                value={r}
                onChange={(e) => set(i, e.target.value)}
              />
              <Button size="icon" variant="ghost" aria-label={`Remove domain address ${i + 1}`} onClick={() => onChange(rows.filter((_, j) => j !== i))}>
                <Trash2 className="h-4 w-4" aria-hidden />
              </Button>
            </div>
            {problem && <p className="text-xs text-destructive">{problem}</p>}
          </div>
        );
      })}
      <Button size="sm" variant="outline" onClick={() => onChange([...rows, ""])}>
        <Plus className="h-3.5 w-3.5" aria-hidden />
        Add address
      </Button>
    </div>
  );
}
