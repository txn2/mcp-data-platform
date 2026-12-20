import { useState } from "react";
import { useSaveAttribute, type AlikeName, type AttributeInput } from "@/api/portal/hooks/attributeAdmin";
import type { AttributeDefinition, AttributeGroup, AttributeType } from "@/api/portal/hooks/attributes";
import { SEVERAL_TYPES, LABELED_TYPES, TYPE_LABEL } from "@/components/attributes/attributeFormat";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { errorText } from "@/pages/projects/projectFormat";
import { AlikeDialog } from "./AlikeDialog";
import { alikeNames, counted } from "./catalogWords";
import { aliasesOf, OptionsEditor, optionDraft, type OptionDraft } from "./OptionsEditor";

// AttributeDialog makes or changes one attribute of a group (#3156): what it
// is called, what it holds, who sees it, and for a choice what it offers. An
// attribute that holds values keeps its type, and is retired, not deleted.

type Draft = Omit<AttributeInput, "options" | "new">;

const BLANK: Omit<Draft, "visibility"> = { label: "", help: "", type: "text", multiple: false, required: false, unit: "", currency: "", show_in_lists: false, retired: false };

/** draftOf is an attribute as its boxes hold it, a new one with its group's visibility. */
function draftOf(group: AttributeGroup, a?: AttributeDefinition): Draft {
  const { label, help, type, visibility, multiple, required, unit, currency, show_in_lists, retired } = { ...BLANK, visibility: group.visibility, ...a };
  return { label, help, type, visibility, multiple, required, unit, currency, show_in_lists, retired };
}

export function AttributeDialog({ group, attribute, onClose, onUse }: { group: AttributeGroup; attribute?: AttributeDefinition; onClose: () => void; onUse: (name: AlikeName) => void }) {
  const save = useSaveAttribute();
  const [draft, setDraft] = useState(() => draftOf(group, attribute));
  const [options, setOptions] = useState<OptionDraft[]>(() => (attribute?.options ?? []).map(optionDraft));
  const set = (patch: Partial<Draft>) => setDraft({ ...draft, ...patch });
  const added = options.filter((o) => !o.key);
  const submit = (patch: Partial<AttributeInput> = {}) =>
    save.mutate(
      {
        group: group.key,
        key: attribute?.key,
        input: {
          ...draft,
          label: draft.label.trim(),
          help: draft.help.trim(),
          options: options.filter((o) => o.key || o.label.trim()).map((o) => ({ ...(o.key ? { key: o.key } : {}), label: o.label.trim(), aliases: aliasesOf(o), retired: !!o.retired })),
          ...patch,
        },
      },
      { onSuccess: onClose },
    );
  const alike = alikeNames(save.error);

  if (alike) {
    const ofOption = alike.some((n) => n.option);
    return (
      <AlikeDialog
        adding={ofOption ? added.map((o) => o.label.trim()).join(", ") : draft.label.trim()}
        names={alike}
        saving={save.isPending}
        onUse={(n) => {
          if (!ofOption) return onUse(n);
          // The option is there already, so the one being added goes; with several, the person says which.
          if (added.length === 1) setOptions(options.filter((o) => o.key));
          save.reset();
        }}
        onCreate={() => submit({ new: true })}
        onClose={save.reset}
      />
    );
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{attribute ? `Edit ${attribute.label}` : ["New attribute", draft.label.trim()].filter(Boolean).join(": ")}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4">
          <div className="space-y-1">
            <Label htmlFor="attr-label">Label</Label>
            <Input id="attr-label" value={draft.label} onChange={(e) => set({ label: e.target.value })} />
          </div>
          <TypeFields draft={draft} held={attribute?.uses ?? 0} group={group} set={set} />
          {draft.type === "choice" && <OptionsEditor options={options} onChange={setOptions} attribute={attribute} group={group.key} kinds={group.kinds} />}
          <div className="space-y-1">
            <Label htmlFor="attr-help">Help</Label>
            <Input id="attr-help" placeholder="Shown under the box" value={draft.help} onChange={(e) => set({ help: e.target.value })} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="attr-visibility">Who sees it</Label>
            <select id="attr-visibility" className="h-9 w-full rounded-md border bg-background px-2 text-sm" value={draft.visibility} onChange={(e) => set({ visibility: e.target.value as Draft["visibility"] })}>
              <option value="readers">Readers</option>
              <option value="managers">Managers</option>
            </select>
          </div>
          <Check label="Required" help="An empty one is flagged. Saving is never refused." checked={draft.required} onChange={(required) => set({ required })} />
          <Check label="Show in lists" checked={draft.show_in_lists} onChange={(show_in_lists) => set({ show_in_lists })} />
          {attribute && <Retire retired={!!attribute.retired} saving={save.isPending} onChange={(retired) => submit({ retired })} />}
          {save.error && (
            <Alert variant="destructive">
              <AlertDescription>{errorText(save.error, "The attribute could not be saved")}</AlertDescription>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button disabled={!draft.label.trim() || save.isPending} onClick={() => submit()}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** TypeFields is an attribute's type and what that type asks: several values, a unit, a currency. */
function TypeFields({ draft, held, group, set }: { draft: Draft; held: number; group: AttributeGroup; set: (patch: Partial<Draft>) => void }) {
  const number = draft.type === "number" || draft.type === "whole_number";
  return (
    <>
      <div className="space-y-1">
        <Label htmlFor="attr-type">Type</Label>
        <select
          id="attr-type"
          className="h-9 w-full rounded-md border bg-background px-2 text-sm disabled:opacity-60"
          disabled={held > 0}
          value={draft.type}
          onChange={(e) => {
            const type = e.target.value as AttributeType;
            set({ type, multiple: draft.multiple && SEVERAL_TYPES.includes(type) });
          }}
        >
          {Object.entries(TYPE_LABEL).map(([type, label]) => (
            <option key={type} value={type}>
              {label}
            </option>
          ))}
        </select>
        {held > 0 && (
          <p className="text-xs text-muted-foreground">
            {counted(held, group.kinds)} {held === 1 ? "holds" : "hold"} a value, so the type stays.
          </p>
        )}
      </div>
      {SEVERAL_TYPES.includes(draft.type) && (
        <Check label="Several values" help={LABELED_TYPES.includes(draft.type) ? "Each can carry a label, such as Mobile or Office." : undefined} checked={draft.multiple} onChange={(multiple) => set({ multiple })} />
      )}
      {number && (
        <div className="space-y-1">
          <Label htmlFor="attr-unit">Unit</Label>
          <Input id="attr-unit" value={draft.unit} onChange={(e) => set({ unit: e.target.value })} />
          <p className="text-xs text-muted-foreground">Shown after the number</p>
        </div>
      )}
      {draft.type === "money" && (
        <div className="space-y-1">
          <Label htmlFor="attr-currency">Currency to start with</Label>
          <Input id="attr-currency" placeholder="USD" maxLength={3} value={draft.currency} onChange={(e) => set({ currency: e.target.value.toUpperCase() })} />
        </div>
      )}
    </>
  );
}

function Check({ label, help, checked, onChange }: { label: string; help?: string; checked: boolean; onChange: (on: boolean) => void }) {
  return (
    <label className="flex items-start gap-2 text-sm">
      <input type="checkbox" className="mt-0.5" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>
        {label}
        {help && <span className="block text-xs text-muted-foreground">{help}</span>}
      </span>
    </label>
  );
}

/** Retire takes an attribute out of use, or puts it back. What items hold stays either way. */
function Retire({ retired, saving, onChange }: { retired: boolean; saving: boolean; onChange: (retired: boolean) => void }) {
  return (
    <div className="space-y-1 border-t pt-4">
      <Button type="button" variant="outline" size="sm" disabled={saving} className={retired ? "" : "border-destructive text-destructive hover:bg-destructive/10 hover:text-destructive"} onClick={() => onChange(!retired)}>
        {retired ? "Restore attribute" : "Retire attribute"}
      </Button>
      <p className="text-xs text-muted-foreground">{retired ? "It can be filled in again." : "What holds a value keeps it, and nobody can fill it in from now on."}</p>
    </div>
  );
}
