import { useState } from "react";
import { Loader2, Pencil } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useUpdateResource } from "@/api/resources/hooks";
import type { Resource } from "@/api/resources/types";

// The Type row of a file's Details, with Change for someone who may change
// the file (#3025): a file filed as the wrong type (logo.svg as text/plain) is
// given its type in place, without sending its bytes again. The server checks
// the choice against the file's name and bytes, as it does on upload.

/** The type a file's extension suggests, for the files people most often retype. */
const byExtension: Record<string, string> = {
  svg: "image/svg+xml",
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  webp: "image/webp",
  pdf: "application/pdf",
  md: "text/markdown",
  txt: "text/plain",
  csv: "text/csv",
  json: "application/json",
  html: "text/html",
  xml: "application/xml",
  yaml: "application/yaml",
  yml: "application/yaml",
  zip: "application/zip",
};

/** The types offered for a file: the one its name suggests first, then the rest. */
export function suggestedTypes(filename: string): string[] {
  const dot = filename.lastIndexOf(".");
  const ext = dot >= 0 ? filename.slice(dot + 1).toLowerCase() : "";
  const first = byExtension[ext];
  const rest = [...new Set(Object.values(byExtension))].filter((t) => t !== first);
  return first ? [first, ...rest] : rest;
}

export function TypeField({ resource: r, canModify }: { resource: Resource; canModify: boolean }) {
  const update = useUpdateResource();
  const [editing, setEditing] = useState(false);
  const [choice, setChoice] = useState("");
  const [changed, setChanged] = useState(false);

  if (!editing) {
    return (
      <span className="flex flex-wrap items-center gap-1.5">
        <span className="font-mono text-xs">{r.mime_type}</span>
        {changed && <Badge variant="success">Changed</Badge>}
        {canModify && (
          <Button
            size="xs"
            variant="ghost"
            onClick={() => {
              setChoice(suggestedTypes(r.filename)[0] ?? r.mime_type);
              update.reset();
              setEditing(true);
            }}
          >
            <Pencil />
            Change
          </Button>
        )}
        {changed && <span className="block w-full text-xs text-muted-foreground">The file&apos;s bytes are unchanged; no new version was made.</span>}
      </span>
    );
  }

  const save = () =>
    update.mutate(
      { id: r.id, update: { content_type: choice.trim() } },
      {
        onSuccess: () => {
          setEditing(false);
          setChanged(true);
        },
      },
    );
  const listId = `type-choices-${r.id}`;
  return (
    <span className="flex w-full flex-col gap-2">
      <Input
        aria-label="Type"
        className="h-8 font-mono text-xs"
        list={listId}
        value={choice}
        disabled={update.isPending}
        onChange={(e) => setChoice(e.target.value)}
      />
      <datalist id={listId}>
        {suggestedTypes(r.filename).map((t) => (
          <option key={t} value={t} />
        ))}
      </datalist>
      <span className="text-xs text-muted-foreground">The file&apos;s bytes aren&apos;t changed and no new version is made.</span>
      {update.error && (
        <Alert variant="destructive">
          <AlertDescription>{(update.error as Error).message}</AlertDescription>
        </Alert>
      )}
      <span className="flex gap-2">
        <Button size="xs" variant="outline" disabled={update.isPending} onClick={() => setEditing(false)}>
          Cancel
        </Button>
        <Button size="xs" disabled={update.isPending || choice.trim() === "" || choice.trim() === r.mime_type} onClick={save}>
          {update.isPending && <Loader2 className="animate-spin" />}
          {update.isPending ? "Saving..." : "Save"}
        </Button>
      </span>
    </span>
  );
}
