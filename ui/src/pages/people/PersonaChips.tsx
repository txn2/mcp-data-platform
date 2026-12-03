import type { PersonaRef } from "@/api/admin/types";
import { Badge } from "@/components/ui/badge";

// PersonaChips are the personas a person holds, in priority order, with
// External beside an external one.
export function PersonaChips({ personas }: { personas: PersonaRef[] }) {
  if (personas.length === 0) return <span className="text-muted-foreground">None</span>;
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      {personas.map((p) => (
        <span key={p.name} className="flex items-center gap-1">
          <Badge variant="secondary">{p.display_name || p.name}</Badge>
          {p.external && <Badge variant="warning">External</Badge>}
        </span>
      ))}
    </span>
  );
}
