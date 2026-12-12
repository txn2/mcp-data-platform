import { useId, useState } from "react";
import { BookOpen, Lightbulb, X } from "lucide-react";
import { useUpdateInsightStatus } from "@/api/admin/hooks";
import { useSearchKnowledgePages } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Textarea } from "@/components/ui/textarea";
import { errorMessage } from "@/lib/utils";

// Replacement is what the reviewer picked to replace the insight: the
// reference the server stores, and what the picker shows for it.
interface Replacement {
  ref: string;
  label: string;
  kind: "page" | "insight";
}

/**
 * SupersedeDialog retires an applied insight as superseded (#3022): it leaves
 * search, and the changeset it produced stays applied, so the text it wrote is
 * kept. The replacement is optional; the note goes into the review history.
 */
export function SupersedeDialog({
  insightId,
  open,
  onOpenChange,
  onDone,
}: {
  insightId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onDone: () => void;
}) {
  const update = useUpdateInsightStatus();
  const [replacement, setReplacement] = useState<Replacement | null>(null);
  const [note, setNote] = useState("");
  const noteId = useId();
  const busy = update.isPending;

  const submit = () => {
    update.mutate(
      {
        id: insightId,
        status: "superseded",
        reviewNotes: note.trim() || undefined,
        supersededBy: replacement?.ref,
      },
      { onSuccess: onDone },
    );
  };

  return (
    <Dialog open={open} onOpenChange={(o) => !busy && onOpenChange(o)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Mark this insight superseded</DialogTitle>
          <DialogDescription>
            It stops coming up in search. Its changeset stays applied, so the page text it wrote
            is kept.
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          <ReplacementField value={replacement} onChange={setReplacement} disabled={busy} />
          <div className="space-y-1.5">
            <Label htmlFor={noteId}>Review note</Label>
            <Textarea
              id={noteId}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              rows={3}
              disabled={busy}
              className="field-sizing-fixed"
            />
          </div>
          {update.isError && (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive"
            >
              {errorMessage(update.error)}
            </div>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={busy}>
            {busy ? "Saving…" : "Mark superseded"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

// ReplacementField picks what replaces the insight: a knowledge page found by
// title, or another insight by its ID.
function ReplacementField({
  value,
  onChange,
  disabled,
}: {
  value: Replacement | null;
  onChange: (r: Replacement | null) => void;
  disabled: boolean;
}) {
  const [kind, setKind] = useState<Replacement["kind"]>("page");
  if (value) {
    const Icon = value.kind === "page" ? BookOpen : Lightbulb;
    return (
      <div className="space-y-1.5">
        <Label>Replaced by (optional)</Label>
        <div className="flex items-center gap-2 rounded-md border px-3 py-2">
          <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          <div className="min-w-0 flex-1">
            <div className="truncate">{value.label}</div>
            <div className="text-xs text-muted-foreground">
              {value.kind === "page" ? "Knowledge page" : "Insight"}
            </div>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            aria-label="Clear"
            onClick={() => onChange(null)}
            disabled={disabled}
          >
            <X />
          </Button>
        </div>
      </div>
    );
  }
  return (
    <div className="space-y-1.5">
      <Label>Replaced by (optional)</Label>
      <div className="flex flex-wrap items-center gap-2">
        <Select value={kind} onValueChange={(v) => setKind(v as Replacement["kind"])}>
          <SelectTrigger size="sm" aria-label="Replacement type">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="page">Knowledge page</SelectItem>
            <SelectItem value="insight">Insight</SelectItem>
          </SelectContent>
        </Select>
        {kind === "page" ? (
          <PageSearch onPick={onChange} disabled={disabled} />
        ) : (
          <InsightIdField onPick={onChange} disabled={disabled} />
        )}
      </div>
      <p className="text-xs text-muted-foreground">
        A knowledge page or another insight. Search pages by title, or give an insight&apos;s ID.
      </p>
    </div>
  );
}

// PageSearch finds knowledge pages by title. The search answers only with
// pages the reviewer can open.
function PageSearch({
  onPick,
  disabled,
}: {
  onPick: (r: Replacement) => void;
  disabled: boolean;
}) {
  const [query, setQuery] = useState("");
  const pages = useSearchKnowledgePages(query, { limit: 8 });
  const rows = pages.data ?? [];
  return (
    <div className="min-w-48 flex-1">
      <SearchInput
        inputClassName="h-8"
        value={query}
        onChange={(e) => setQuery(e.target.value)}
        placeholder="Search knowledge pages..."
        disabled={disabled}
      />
      {query.trim().length > 0 && (
        <ul className="mt-2 max-h-48 overflow-y-auto rounded-md border">
          {rows.length === 0 ? (
            <li className="px-3 py-2 text-sm text-muted-foreground">No matches.</li>
          ) : (
            rows.map((s) => (
              <li key={s.page.id}>
                <Button
                  type="button"
                  variant="ghost"
                  className="h-auto w-full justify-start rounded-none px-3 py-2 font-normal"
                  onClick={() =>
                    onPick({ ref: `mcp:knowledge_page:${s.page.id}`, label: s.page.title, kind: "page" })
                  }
                  disabled={disabled}
                >
                  <span className="truncate">{s.page.title}</span>
                </Button>
              </li>
            ))
          )}
        </ul>
      )}
    </div>
  );
}

// InsightIdField takes another insight's ID, which the server checks exists.
function InsightIdField({
  onPick,
  disabled,
}: {
  onPick: (r: Replacement) => void;
  disabled: boolean;
}) {
  const [id, setId] = useState("");
  const trimmed = id.trim();
  return (
    <div className="flex min-w-48 flex-1 gap-2">
      <Input
        aria-label="Insight ID"
        className="h-8"
        value={id}
        onChange={(e) => setId(e.target.value)}
        placeholder="Insight ID"
        disabled={disabled}
      />
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={disabled || trimmed === ""}
        onClick={() => onPick({ ref: `mcp:insight:${trimmed}`, label: trimmed, kind: "insight" })}
      >
        Use
      </Button>
    </div>
  );
}
