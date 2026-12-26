import { useNameAnswer, type Catalog, type NameAnswer } from "@/api/admin/hooks/apiCatalogs";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/text-field";
import { sayCount } from "@/lib/values";

// The name, the version and the ID of a catalog (#3457). Two catalogs with one
// name are versions of the same API.

export interface Names {
  name: string;
  version: string;
  /** Null: made from the name and the version. */
  id: string | null;
}

const ID = /^[a-z0-9]([a-z0-9-]{0,98}[a-z0-9])?$/;
const checkId = (id: string) => (ID.test(id.trim()) ? "" : "Use up to 100 lowercase letters, digits and hyphens. Do not start or end with a hyphen.");

interface Props {
  value: Names;
  onChange: (value: Names) => void;
  /** What the server refused in the last try, by field. */
  refused?: { field: string; text: string };
  /** The one that is changed. Its ID stays. */
  of?: Catalog;
  /** Only the version is asked, for a copy of this one. */
  copyOf?: Catalog;
}

function helpOf(copyOf?: Catalog): string {
  if (!copyOf) return "For example 3 or 2026-12. Leave empty if there is only one version.";
  return copyOf.version ? `The copied catalog is version ${copyOf.version}.` : "The copied catalog has no version.";
}

/** The answer of the server about a name, a version or an ID that is taken. */
function sayTaken(answer: NameAnswer | undefined, field: NameAnswer["field"]) {
  return answer && !answer.available && answer.field === field ? (answer.reason ?? "") : "";
}

export function NameFields({ value, onChange, refused, of, copyOf }: Props) {
  const answer = useNameAnswer({ name: value.name, version: value.version, id: value.id ?? "", except: of?.id, enabled: !copyOf || value.version.trim() !== "" });
  const taken = (field: NameAnswer["field"]) => () => sayTaken(answer, field);
  const error = (field: string) => (refused?.field === field ? refused.text : undefined);
  return (
    <>
      {!copyOf && (
        <div className="grid gap-1.5">
          <TextField label="Name" required missing="Enter a name." max={200} value={value.name} onChange={(name) => onChange({ ...value, name })} check={taken("name")} error={error("name")} />
          {!of && <OtherVersions versions={answer?.versions ?? 0} />}
        </div>
      )}
      <VersionField value={value.version} onChange={(version) => onChange({ ...value, version })} copyOf={copyOf} taken={taken("version")} error={error("version")} />
      {!of && <Id own={value.id} made={answer?.id} onChange={(id) => onChange({ ...value, id })} taken={taken("id")} error={error("id")} />}
    </>
  );
}

function VersionField({ value, onChange, copyOf, taken, error }: { value: string; onChange: (value: string) => void; copyOf?: Catalog; taken: () => string; error?: string }) {
  const required = Boolean(copyOf) || (value.trim() === "" && taken() !== "");
  return <TextField label={copyOf ? "New version" : "Version"} required={required} missing={taken() || "Enter the new version."} max={100} help={helpOf(copyOf)} value={value} onChange={onChange} check={taken} error={error} />;
}

interface IdProps {
  own: string | null;
  /** The one the server would make. */
  made?: string;
  onChange: (id: string) => void;
  taken: () => string;
  error?: string;
}

function Id({ own, made, onChange, taken, error }: IdProps) {
  if (own === null) return made ? <MadeId id={made} onChange={() => onChange(made)} /> : null;
  return <TextField label="ID" required code max={100} missing="Enter an ID." help="Lowercase letters, digits and hyphens. The ID cannot be changed later." value={own} onChange={onChange} check={(id) => checkId(id) || taken()} error={error} />;
}

function OtherVersions({ versions }: { versions: number }) {
  if (versions === 0) return null;
  return <p role="status" className="text-muted-foreground">There {versions === 1 ? "is a catalog" : `are ${sayCount(versions)} catalogs`} with this name. This becomes a new version.</p>;
}

function MadeId({ id, onChange }: { id: string; onChange: () => void }) {
  return (
    <p className="text-muted-foreground wrap-anywhere">
      ID: <code className="font-mono text-code">{id}</code>. The ID cannot be changed later. <Button type="button" variant="link" size="text" onClick={onChange}>Change</Button>
    </p>
  );
}
