import { Badge } from "@/components/ui/badge";

// What both tables of the Secrets page show the same way: where a secret may
// be sent and for whom.

export function Names({ names }: { names: string[] }) {
  return (
    <div className="flex flex-wrap gap-1">
      {names.map((n) => (
        <Badge key={n} variant="secondary" className="max-w-full font-mono" title={n}>
          {n}
        </Badge>
      ))}
    </div>
  );
}

/** Personas is who a secret may be used by; a secret that names no persona is for any. */
export function Personas({ names }: { names: string[] }) {
  if (names.length === 0) return <span className="text-sm text-muted-foreground">Any</span>;
  return <Names names={names} />;
}
