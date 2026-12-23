import { useCallback, useState } from "react";
import { usePersonasDeciding } from "@/api/admin/hooks";
import type { PersonaSummary } from "@/api/admin/types";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { Button } from "@/components/ui/button";

// The personas whose rules decide about one tool (#3551), which a tool's page
// links to as ?affects=<tool>.

const AFFECTS = "affects";
const NONE: string[] = [];

export interface ToolPersonas {
  /** The tool the address names, or null for every persona. */
  tool: string | null;
  /** The personas to list: every one, or the ones deciding about the tool. */
  listed: PersonaSummary[];
  waiting: boolean;
  failed: boolean;
  retry: () => void;
  showAll: () => void;
}

export function useToolPersonas(personas: PersonaSummary[]): ToolPersonas {
  const [tool, setTool] = useState(() => new URLSearchParams(window.location.search).get(AFFECTS) || null);
  const deciding = usePersonasDeciding(tool, personas.map((p) => p.name));
  const names = deciding.names ?? NONE;
  const showAll = useCallback(() => {
    const url = new URL(window.location.href);
    url.searchParams.delete(AFFECTS);
    window.history.replaceState(window.history.state, "", url.pathname + url.search + url.hash);
    setTool(null);
  }, []);
  return {
    tool,
    listed: tool ? personas.filter((p) => names.includes(p.name)) : personas,
    waiting: tool !== null && deciding.names === undefined,
    failed: tool !== null && deciding.failed,
    retry: deciding.retry,
    showAll,
  };
}

/** ToolPersonasHeader says what the list is narrowed to, and widens it again. */
export function ToolPersonasHeader({ view }: { view: ToolPersonas }) {
  if (!view.tool) return null;
  return (
    <div className="space-y-1 text-xs text-muted-foreground">
      <p>
        Personas with a rule about <span className="font-mono break-all text-foreground">{view.tool}</span>
      </p>
      <Button type="button" variant="link" size="xs" className="px-0" onClick={view.showAll}>
        Show all personas
      </Button>
      {view.failed && (
        <LoadFailed title="Some personas could not be checked" onRetry={view.retry}>
          They are left out of this list.
        </LoadFailed>
      )}
    </div>
  );
}

/** emptyText is what an empty list says. */
export function emptyText(view: ToolPersonas): string {
  if (view.waiting) return "Loading...";
  return view.tool ? "No persona has a rule about this tool, so none of them can use it." : "No personas configured";
}
