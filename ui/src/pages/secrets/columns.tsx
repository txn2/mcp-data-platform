import type { SecretRow } from "@/api/admin/hooks/secrets";
import type { ListColumn } from "@/components/ui/list";
import { Gap, When } from "@/components/ui/values";
import { sayWhen } from "@/lib/values";
import { endText, LastUsed, lastUsedText, sayUses, sentTo, Trouble, Value, valueText } from "./words";

const Small = ({ children }: { children: React.ReactNode }) => <span className="block truncate text-xs text-muted-foreground">{children}</span>;

function First({ items }: { items: string[] }) {
  if (items.length === 0) return <Gap kind="none">Not set</Gap>;
  return <span className="block min-w-0"><span className="block truncate">{items[0]}</span>{items.length > 1 && <Small>and {items.length - 1} more</Small>}</span>;
}

const reasons = (s: SecretRow, project: string) => s.projects.filter((p) => p.id === project).flatMap((p) => p.reasons.map((r) => r.text));

export function personasText(s: SecretRow, nameOf: (persona: string) => string) {
  if (s.state === "not_stored") return "Not set";
  if (s.application) return "Only its own runs";
  return s.allow_personas.map(nameOf).join(", ") || "All";
}

interface Names {
  /** The one project that the list is narrowed to. */
  project?: string;
  personas: (persona: string) => string;
  nameOf: (email: string) => string;
}

const why = (project: string): ListColumn<SecretRow> => ({ id: "why", label: "Why it is in the project", text: (s) => reasons(s, project).join(". "), cell: (s) => <First items={reasons(s, project)} />, width: 200 });

export function columnsOf({ project, personas, nameOf }: Names): ListColumn<SecretRow>[] {
  return [
    // In a project, why each one is there comes first. It is a column of its own, so the choice of columns is kept.
    ...(project ? [why(project)] : []),
    { id: "to", label: "May be sent to", text: (s) => s.allow_connections.map(sentTo).join(", "), cell: (s) => <First items={s.allow_connections.map(sentTo)} />, width: 170 },
    { id: "value", label: "Value", text: valueText, cell: (s) => <Value s={s} />, width: 170, order: "time" },
    { id: "personas", label: "Personas", text: (s) => personasText(s, personas), cell: (s) => <span className="line-clamp-2 whitespace-normal wrap-anywhere">{personasText(s, personas)}</span>, width: 130 },
    { id: "used", label: "Used by", text: sayUses, cell: (s) => (s.used_by.total ? <span className="line-clamp-2 whitespace-normal">{sayUses(s)}</span> : <Gap kind="none">Nothing</Gap>), width: 150 },
    { id: "last", label: "Last used", text: lastUsedText, cell: (s) => <LastUsed s={s} />, width: 105, order: "time" },
    {
      id: "changed",
      label: "Changed",
      text: (s) => (s.state === "not_stored" ? "Never" : `${sayWhen(new Date(s.updated_at))}, ${nameOf(s.updated_by)}`),
      cell: (s) => (s.state === "not_stored" ? <Gap kind="never" /> : <span className="block min-w-0"><When at={s.updated_at} /><Small>{nameOf(s.updated_by)}</Small></span>),
      width: 125,
      order: "time",
      hidden: true,
    },
  ];
}

/** A row on a phone: what is wrong with it, or where it goes and who can use it. */
export function lineOf(s: SecretRow, personas: string): React.ReactNode[] {
  const trouble = Trouble({ s }) && <Trouble key="trouble" s={s} />;
  if (trouble) return s.state === "not_stored" ? [trouble] : [trouble, endText(s), lastUsedText(s)].filter(Boolean);
  const [to = "", ...more] = s.allow_connections.map(sentTo);
  return [more.length ? `${to} and ${more.length} more` : to, personas === "All" ? "All personas" : personas, lastUsedText(s)];
}
