import { useMemo, useState } from "react";
import { useUnlinkItem, type ProjectSecret, type ProjectSecrets as Secrets, type ProjectView } from "@/api/portal/hooks/projects";
import { byShortName, matchesSecret, SECRET_KIND, SecretName, SecretReasons, shortName } from "@/components/projects/SecretReasons";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useIsMobile } from "@/hooks/useIsMobile";
import { errorText, formatDate, listOf } from "./projectFormat";
import { UnlinkItemDialog } from "./ProjectSiteAccess";
import { SectionHeader } from "./SectionTable";
import { KIND_ICON } from "./sectionIcons";

// The stored secrets a project's work uses (#3158). The server names only
// the ones the reader may see by name and counts the rest; no value is ever
// sent. A project whose work uses none has no section.

/** The section's title, which is also the name it is remembered collapsed under. */
export const SECRETS_TITLE = "Secrets";

const ID = "project-secrets";

/** matchingSecrets is the secrets named to the reader that the Overview's search leaves. */
export function matchingSecrets(secrets: Secrets | undefined, query: string): ProjectSecret[] {
  return (secrets?.named ?? []).filter((s) => matchesSecret(s, query)).sort(byShortName);
}

/** hiddenLine is how the secrets the reader is not told the names of are counted. */
function hiddenLine(hidden: number, named: number): string {
  if (named > 0) return hidden === 1 ? "1 more this project's work uses" : `${hidden} more this project's work uses`;
  return hidden === 1 ? "1 secret this project's work uses" : `${hidden} secrets this project's work uses`;
}

interface SectionProps {
  view: Pick<ProjectView, "id" | "name" | "admin">;
  secrets: Secrets | undefined;
  query: string;
  collapsed: boolean;
  onToggle: () => void;
  onNavigate: (path: string) => void;
  onLink: () => void;
}

export function ProjectSecrets(props: SectionProps) {
  const { view, secrets, query, collapsed, onNavigate } = props;
  const rows = useMemo(() => matchingSecrets(secrets, query), [secrets, query]);
  // What the reader is not told the name of has no name to search by.
  const hidden = query.trim() ? 0 : (secrets?.hidden ?? 0);
  if (rows.length + hidden === 0) return null;
  const admin = view.admin
    ? { list: listOf("secret", view.id), onLink: props.onLink }
    : {};
  return (
    <section aria-labelledby={ID} className="overflow-hidden rounded-xl border bg-card">
      <SectionHeader id={ID} kind="secret" title={SECRETS_TITLE} count={rows.length + hidden} icon={KIND_ICON.secret} collapsed={collapsed} onToggle={props.onToggle} onNavigate={onNavigate} {...admin} />
      {!collapsed && (
        <div id={`${ID}-body`}>
          {rows.length > 0 && <Removable view={view} rows={rows} onNavigate={onNavigate} />}
          {hidden > 0 && <p className={`px-4 py-2 text-xs text-muted-foreground ${rows.length > 0 ? "border-t" : ""}`}>{hiddenLine(hidden, rows.length)}</p>}
        </div>
      )}
    </section>
  );
}

/** Removable is the secrets named, and for an administrator taking one they linked off the project. */
function Removable({ view, rows, onNavigate }: Pick<SectionProps, "view" | "onNavigate"> & { rows: ProjectSecret[] }) {
  const unlink = useUnlinkItem(view.id);
  const [removing, setRemoving] = useState<ProjectSecret | null>(null);
  const [removed, setRemoved] = useState("");
  const confirm = (s: ProjectSecret) => {
    setRemoved(shortName(s));
    setRemoving(null);
    unlink.mutate({ kind: "secret", item: s.name });
  };
  return (
    <>
      {unlink.isError && (
        <p role="alert" className="border-b px-4 py-2 text-sm text-destructive">
          {removed} was not removed: {errorText(unlink.error, "the project could not be changed")}
        </p>
      )}
      <Rows rows={rows} canRemove={!!view.admin} onNavigate={onNavigate} onRemove={setRemoving} />
      {removing && <UnlinkItemDialog name={shortName(removing)} projectName={view.name} onClose={() => setRemoving(null)} onConfirm={() => confirm(removing)} />}
    </>
  );
}

interface RowsProps {
  rows: ProjectSecret[];
  canRemove: boolean;
  onNavigate: (path: string) => void;
  onRemove: (s: ProjectSecret) => void;
}

/** changed is who last changed a secret and when, as far as the reader is told. */
const changed = (s: ProjectSecret) => [s.updated_by, formatDate(s.updated_at)].filter(Boolean).join(", ");

function Rows(props: RowsProps) {
  const phone = useIsMobile();
  if (phone) return <Stacked {...props} />;
  const { rows, canRemove, onNavigate } = props;
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Name</TableHead>
          <TableHead>Kind</TableHead>
          <TableHead>Why it is here</TableHead>
          <TableHead>Changed</TableHead>
          {canRemove && (
            <TableHead>
              <span className="sr-only">Actions</span>
            </TableHead>
          )}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((s) => (
          <TableRow key={s.name}>
            <TableCell className="whitespace-normal break-words">
              <SecretName secret={s} onNavigate={onNavigate} />
            </TableCell>
            <TableCell>{SECRET_KIND[s.kind]}</TableCell>
            <TableCell className="min-w-[14rem] whitespace-normal break-words">
              <SecretReasons secret={s} onNavigate={onNavigate} />
            </TableCell>
            <TableCell className="text-muted-foreground">{changed(s) || "—"}</TableCell>
            {canRemove && (
              <TableCell className="text-right">
                <Remove {...props} secret={s} />
              </TableCell>
            )}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** Stacked is the same secrets on a phone: the name and kind, and the reasons under them. */
function Stacked(props: RowsProps) {
  return (
    <ul className="divide-y">
      {props.rows.map((s) => (
        <li key={s.name} className="flex items-start gap-2 px-4 py-2.5 text-sm">
          <div className="min-w-0 flex-1 break-words">
            <SecretName secret={s} onNavigate={props.onNavigate} /> <span className="text-muted-foreground">{SECRET_KIND[s.kind]}</span>
            <div className="text-xs text-muted-foreground">
              <SecretReasons secret={s} onNavigate={props.onNavigate} />
            </div>
          </div>
          {props.canRemove && <Remove {...props} secret={s} />}
        </li>
      ))}
    </ul>
  );
}

/** Remove takes a secret an administrator linked off the project; one the work uses has none. */
function Remove({ secret, onRemove }: RowsProps & { secret: ProjectSecret }) {
  if (!secret.linked) return null;
  return (
    <Button variant="ghost" size="sm" aria-label={`Remove ${shortName(secret)} from the project`} onClick={() => onRemove(secret)}>
      Remove
    </Button>
  );
}
