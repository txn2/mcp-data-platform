import { Boxes, CircleAlert, TriangleAlert } from "lucide-react";

import type { ServerList } from "@/api/list";
import { COUNTS_AGAIN, LIST_KEY, LIST_PATH, type AppNote, type AppRow } from "@/api/applications/list";
import { useHomeList } from "@/api/portal/hooks/homeList";
import { useNames } from "@/api/portal/hooks/names";
import { NOTE_TONE, PAGE, pageOf, sayNote, sayRelease } from "@/pages/applications/words";
import { useAuthStore } from "@/stores/auth";
import { Row, Rows } from "../Part";
import type { Go, Settings, Widget } from "./contract";

/** What a person has to do something about. A status that is being read is not one of them. */
const ATTENTION = ["problems", "blocked", "failed_migration", "migrations", "unreleased"];
const ORDERS: Record<string, string> = { updated: "-updated", name: "name" };

function queryOf({ show, sort, n }: Settings, me: string): [string, string | number][] {
  const only: [string, string][] = show === "mine" ? [["f.owner", me]] : show === "attention" ? ATTENTION.map((kind) => ["f.status", kind]) : [];
  return [...only, ["sort", ORDERS[String(sort)]!], ["per_page", Number(n)]];
}

const LOUD = { bad: { icon: CircleAlert, look: "text-destructive" }, warn: { icon: TriangleAlert, look: "text-warn" } };

/** The most serious thing to know about it, and how many more there are. */
function Note({ notes: [first, ...more] }: { notes: AppNote[] }) {
  if (!first) return null;
  const text = `${sayNote(first)}${more.length > 0 ? ` and ${more.length} more` : ""}`;
  const loud = LOUD[NOTE_TONE[first.kind] as keyof typeof LOUD];
  if (!loud) return <>{text}</>;
  return <span className={loud.look}><loud.icon aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />{text}</span>;
}

/** "dev 15", "prod 14": as many as there are, below each other where they do not fit. */
const Releases = ({ of }: { of: AppRow["environments"] }) => (
  <span className="flex flex-wrap justify-end gap-1">
    {of?.map(({ name, release }) => (
      <span key={name} title={`${name}: ${sayRelease(release)}`} className="max-w-full rounded-sm border px-1.5 text-xs/5">
        {name} {release > 0 ? release : <><span aria-hidden>–</span><span className="sr-only">{sayRelease(0)}</span></>}
      </span>
    ))}
  </span>
);

const useMe = () => useAuthStore((s) => s.user?.email?.toLowerCase() ?? "");

function List({ data: { items }, settings, onNavigate }: { data: ServerList<AppRow>; settings: Settings; onNavigate: Go }) {
  const me = useMe();
  const names = useNames(items.map((a) => a.owner_email));
  const ownerOf = (email: string) => (email && email.toLowerCase() !== me ? ` · ${names[email.toLowerCase()] ?? email}` : "");
  return (
    <Rows>
      {items.map((a) => (
        <Row
          key={a.id}
          icon={Boxes}
          name={a.name}
          line={<><Note notes={a.notes ?? []} />{ownerOf(a.owner_email)}</>}
          {...(settings.releases ? { end: <Releases of={a.environments} /> } : { at: a.updated_at })}
          to={pageOf(a.name)}
          onNavigate={onNavigate}
        />
      ))}
    </Rows>
  );
}

/** The state of each application and the release that each environment has (#3667). */
export const applications: Widget<ServerList<AppRow> & { reading: number }> = {
  useRead: (settings, on) => {
    const me = useMe();
    // The server answers with what it knows and counts a slow application behind it.
    return useHomeList<AppRow, { reading: number }>({ section: LIST_KEY, path: LIST_PATH, query: queryOf(settings, me), on, again: ({ reading }) => (reading > 0 ? COUNTS_AGAIN : false) });
  },
  count: ({ items }) => items.length,
  link: { label: "All applications", to: PAGE },
  none: ({ show }) => (show === "attention" ? "No application needs attention." : "You have no applications yet."),
  Show: List,
};
