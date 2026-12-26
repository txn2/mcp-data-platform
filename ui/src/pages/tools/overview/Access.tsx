import type { ToolAccess } from "@/api/admin/hooks/tools";
import { SectionCard } from "@/components/patterns/SectionCard";
import { personaPage } from "@/lib/peopleWords";
import { sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";

const FIRST = 8;

function Personas({ title, list, go }: { title: string; list: ToolAccess[]; go: (path: string) => void }) {
  if (list.length === 0) return null;
  return (
    <div>
      <h3 className="font-semibold">{title}</h3>
      <Few items={list} few={FIRST} label={title} idOf={(a) => a.persona}>
        {(a) => (
          <li className="py-1">
            <InnerLink to={personaPage(a.persona)} go={go}>{a.name}</InnerLink>
            {a.no_connection && <span className="block text-muted-foreground">Its tools rule allows it, but it may not use the connection</span>}
          </li>
        )}
      </Few>
    </div>
  );
}

function Said({ may, all }: { may: number; all: number }) {
  if (may === 0) return <><b>No persona</b> may use it.</>;
  if (may === all) return <><b>All {all > 1 && `${sayCount(all)} `}personas</b> may use it.</>;
  return <><b>{sayCount(may)} of {sayCount(all)}</b> personas may use it.</>;
}

/** Which personas may use the tool, in short. The rules behind it are on the tab Visibility. */
export function Access({ access, rulesPath, go }: { access: ToolAccess[]; rulesPath: string; go: (path: string) => void }) {
  const may = access.filter((a) => a.may);
  return (
    <SectionCard title="Who may use it">
      <div className="grid gap-2.5">
        {access.length === 0 ? (
          <>
            <p>There are no personas yet, so only people with the persona from the server’s configuration file can use it.</p>
            <InnerLink to="/admin/personas" go={go}>Go to Personas</InnerLink>
          </>
        ) : (
          <>
            <p><Said may={may.length} all={access.length} /></p>
            <Personas title="May use it" list={may} go={go} />
            <Personas title="May not use it" list={access.filter((a) => !a.may)} go={go} />
            <InnerLink to={rulesPath} go={go}>See the rules that decide</InnerLink>
          </>
        )}
      </div>
    </SectionCard>
  );
}
