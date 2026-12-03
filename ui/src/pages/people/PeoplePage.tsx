import { useState } from "react";
import { Contact, Plus, Search } from "lucide-react";
import { usePeople } from "@/api/admin/hooks";
import type { PeopleCounts, PeopleFilter, PersonRow } from "@/api/admin/types";
import { EmptyState } from "@/components/patterns/EmptyState";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useDebounced } from "@/lib/useDebounced";
import { openRowProps } from "@/lib/openRow";
import { cn } from "@/lib/utils";
import { PanelShell } from "@/pages/settings/panels";
import { AddPersonDialog } from "./PersonDialogs";
import { PersonaChips } from "./PersonaChips";
import { comesFrom, displayName, lastSignIn } from "./peopleText";

// PeoplePage is Admin > Users (#2269, #2882, #2883): everyone who has signed
// in or an administrator added, the personas each holds now, and where those
// come from.

const FILTERS: { id: PeopleFilter; label: string }[] = [
  { id: "all", label: "All" },
  { id: "assigned", label: "Assigned in the platform" },
  { id: "identity_provider", label: "From identity provider roles" },
  { id: "not_signed_in", label: "Not signed in yet" },
  { id: "no_access", label: "No access" },
];

export function personPath(email: string): string {
  return `/admin/users/${encodeURIComponent(email)}`;
}

export function PeoplePage({
  onNavigate,
}: {
  onNavigate: (path: string) => void;
}) {
  const [filter, setFilter] = useState<PeopleFilter>("all");
  const [query, setQuery] = useState("");
  const q = useDebounced(query.trim(), 250);
  const { data, isLoading, error } = usePeople(filter, q);
  const [adding, setAdding] = useState(false);
  const people = data?.people ?? [];

  return (
    <PanelShell
      icon={Contact}
      title="Users"
      description="People who have signed in, and people an administrator added."
      action={
        <Button type="button" size="sm" onClick={() => setAdding(true)}>
          <Plus />
          Add person
        </Button>
      }
    >
      {adding && (
        <AddPersonDialog
          onClose={() => setAdding(false)}
          onAdded={(email) => onNavigate(personPath(email))}
        />
      )}
      <div className="flex flex-wrap items-center gap-3 border-b px-5 py-2">
        <div className="relative w-full max-w-sm">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search by name or address"
            aria-label="Search people"
            className="h-8 pl-8"
          />
        </div>
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="Show">
          {FILTERS.map((f) => (
            <FilterButton
              key={f.id}
              label={f.label}
              count={data?.counts ? countOf(data.counts, f.id) : undefined}
              on={filter === f.id}
              onClick={() => setFilter(f.id)}
            />
          ))}
        </div>
      </div>

      <div className="flex-1 overflow-auto">
        <PeopleBody
          people={people}
          loading={isLoading}
          failed={!!error}
          narrowed={!!q || filter !== "all"}
          onNavigate={onNavigate}
        />
      </div>
      {data && (
        <p className="border-t px-5 py-2 text-xs text-muted-foreground">
          {data.combine === "all"
            ? "Personas combine: a person holds every persona their roles grant. "
            : "A person whose roles grant several personas holds the one with the highest priority. "}
          <button
            type="button"
            className="text-primary underline-offset-4 hover:underline"
            onClick={() => onNavigate("/admin/settings/personas")}
          >
            Change in Settings &gt; Personas
          </button>
        </p>
      )}
    </PanelShell>
  );
}

function countOf(c: PeopleCounts, id: PeopleFilter): number {
  return c[id];
}

/** aliasesOf are the addresses other than the one shown. */
function aliasesOf(aliases: string[], primary: string, email: string): string[] {
  return [email, ...aliases].filter((a, i, all) => a !== primary && all.indexOf(a) === i);
}

function FilterButton({
  label,
  count,
  on,
  onClick,
}: {
  label: string;
  count?: number;
  on: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        "h-8 rounded-full border px-3 text-sm",
        on ? "border-primary bg-primary/10 text-foreground" : "bg-background hover:bg-accent",
      )}
    >
      {label}
      {count !== undefined && (
        <>
          {" "}
          <span className="ml-1 text-muted-foreground">{count}</span>
        </>
      )}
    </button>
  );
}

function PeopleBody({
  people,
  loading,
  failed,
  narrowed,
  onNavigate,
}: {
  people: PersonRow[];
  loading: boolean;
  failed: boolean;
  narrowed: boolean;
  onNavigate: (path: string) => void;
}) {
  if (loading) return <p className="py-16 text-center text-sm text-muted-foreground">Loading...</p>;
  if (failed) return <p className="py-16 text-center text-sm text-destructive">People could not be read.</p>;
  if (people.length === 0) {
    return (
      <div className="p-5">
        <EmptyState icon={Contact}>
          <p>{narrowed ? "No one matches" : "No one yet"}</p>
        </EmptyState>
      </div>
    );
  }
  return (
    <Table>
      <TableHeader>
        <TableRow className="bg-muted/30 text-xs text-muted-foreground hover:bg-muted/30">
          <TableHead className="px-5">Person</TableHead>
          <TableHead className="px-5">Personas</TableHead>
          <TableHead className="px-5">Comes from</TableHead>
          <TableHead className="px-5">Last sign-in</TableHead>
          <TableHead className="w-20 px-5" />
        </TableRow>
      </TableHeader>
      <TableBody>
        {people.map((p) => (
          <PersonListRow key={p.email} person={p} onOpen={() => onNavigate(personPath(p.email))} />
        ))}
      </TableBody>
    </Table>
  );
}

function PersonListRow({ person: p, onOpen }: { person: PersonRow; onOpen: () => void }) {
  const others = aliasesOf(p.aliases, p.primary_email, p.email);
  return (
    <TableRow {...openRowProps(onOpen)}>
      <TableCell className="px-5 py-2.5">
        <div className="flex flex-col">
          <span className="font-medium">{displayName(p)}</span>
          <span className="text-xs text-muted-foreground">{p.primary_email}</span>
          {others.length > 0 && <span className="text-xs text-muted-foreground">Also {others.join(", ")}</span>}
        </div>
      </TableCell>
      <TableCell className="px-5">
        {p.source === "no_access" ? <Badge variant="danger">No access</Badge> : <PersonaChips personas={p.personas} />}
      </TableCell>
      <TableCell className="px-5 text-sm">
        {p.source === "assigned" ? (
          <Badge variant="info">Assigned in the platform</Badge>
        ) : (
          <span className="text-muted-foreground">{comesFrom(p)}</span>
        )}
      </TableCell>
      <TableCell className="px-5 text-sm">
        {p.signed_in ? lastSignIn(p.last_seen_at) : <Badge variant="warning">Not signed in yet</Badge>}
      </TableCell>
      <TableCell className="px-5">
        <Button type="button" size="xs" variant="outline" onClick={onOpen}>
          Open
        </Button>
      </TableCell>
    </TableRow>
  );
}
