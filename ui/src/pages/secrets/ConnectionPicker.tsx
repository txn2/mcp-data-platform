import { useMemo, useState } from "react";
import { Plus, X } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { sortNames } from "@/lib/sortByName";
import { isPlatformUse } from "./secretForm";

// ConnectionPicker is the connections a secret is allowed for, each a chip
// that can be taken off, and Add, which finds one among the connections there
// are. A name no connection has yet can be added too (#3199): a secret may be
// created before the connection that will send it.
export function ConnectionPicker({
  chosen,
  known,
  loading,
  onChange,
}: {
  chosen: string[];
  known: string[];
  loading: boolean;
  onChange: (names: string[]) => void;
}) {
  return (
    <div role="group" aria-label="Connections" className="flex flex-wrap items-center gap-2">
      {sortNames(chosen).map((name) => (
        <Badge key={name} variant="secondary" className="max-w-full gap-1 font-mono" title={name}>
          <span className="truncate">{name}</span>
          <button
            type="button"
            aria-label={`Remove ${name}`}
            onClick={() => onChange(chosen.filter((n) => n !== name))}
            className="rounded-full text-muted-foreground hover:text-foreground"
          >
            <X className="size-3" />
          </button>
        </Badge>
      ))}
      <AddConnection
        offered={sortNames(known.filter((n) => !chosen.includes(n)))}
        chosen={chosen}
        loading={loading}
        onAdd={(name) => onChange(sortNames([...chosen, name]))}
      />
    </div>
  );
}

function AddConnection({
  offered,
  chosen,
  loading,
  onAdd,
}: {
  offered: string[];
  chosen: string[];
  loading: boolean;
  onAdd: (name: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const typed = q.trim();
  const found = useMemo(() => offered.filter((n) => n.toLowerCase().includes(typed.toLowerCase())), [offered, typed]);
  const isNew = typed !== "" && !offered.includes(typed) && !chosen.includes(typed) && !isPlatformUse(typed);
  const add = (name: string) => {
    onAdd(name);
    setQ("");
    setOpen(false);
  };
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" size="sm" aria-label="Add a connection">
          <Plus />
          Add
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-72 p-2">
        <Input
          type="search"
          aria-label="Find a connection"
          placeholder="Connection name"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => e.stopPropagation()}
          className="mb-2 h-8"
        />
        <div role="listbox" aria-label="Connections to add" className="max-h-64 overflow-auto">
          {found.map((name) => (
            <Choice key={name} onPick={() => add(name)}>
              <span className="font-mono">{name}</span>
            </Choice>
          ))}
          {isNew && (
            <Choice onPick={() => add(typed)}>
              Add <span className="font-mono">{typed}</span>
              <span className="block text-xs text-muted-foreground">No connection has this name yet.</span>
            </Choice>
          )}
        </div>
        {found.length === 0 && !isNew && (
          <p className="px-2 py-1 text-sm text-muted-foreground">
            {loading ? "Loading..." : "Type the name of a connection."}
          </p>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function Choice({ onPick, children }: { onPick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      role="option"
      aria-selected={false}
      onClick={onPick}
      className="block w-full rounded px-2 py-1 text-left text-sm break-all hover:bg-accent"
    >
      {children}
    </button>
  );
}
