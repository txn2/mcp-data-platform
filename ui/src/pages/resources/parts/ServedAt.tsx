import { useSiteAddresses } from "@/api/resources/siteAddresses";
import type { Resource } from "@/api/resources/types";

/**
 * ServedAt is the address a file answers at on each site that serves its folder
 * (#3568), and the name it was given, which answers too. Nothing for a file no
 * site serves.
 */
export function ServedAt({ resource: r }: { resource: Resource }) {
  const { data, error } = useSiteAddresses(r.id);
  if (error) return <p className="text-xs text-destructive">The addresses of this file on sites could not be read.</p>;
  if (!data || (data.addresses.length === 0 && !data.others)) return null;
  const some = data.addresses.length > 0;
  return (
    <div className="space-y-2" data-testid="served-at">
      <h3 className="text-sm font-medium">Addresses on sites</h3>
      {some && (
        <ul className="space-y-1.5">
          {data.addresses.map((a) => (
            <li key={a.address} className="text-xs">
              <span className="block text-muted-foreground">
                {a.site}, {a.environment}
              </span>
              <a href={a.address} target="_blank" rel="noopener noreferrer" className="break-all font-mono text-primary hover:underline">
                {a.address}
              </a>
            </li>
          ))}
        </ul>
      )}
      {some && <OriginalName resource={r} />}
      {data.others && <p className="text-xs text-muted-foreground">{some ? "It also answers" : "It answers"} at site addresses you cannot open.</p>}
    </div>
  );
}

/** OriginalName is the name the file was given, when it is not its address. */
function OriginalName({ resource: r }: { resource: Resource }) {
  if (!r.original_filename || r.original_filename === r.filename) return null;
  return (
    <p className="text-xs text-muted-foreground">
      Pages that ask for this file as <span className="break-all font-mono">{r.original_filename}</span> get it too.
    </p>
  );
}
