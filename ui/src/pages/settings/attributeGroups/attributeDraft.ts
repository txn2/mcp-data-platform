import type { AttributeInput, CatalogGroup } from "@/api/admin/hooks/attributeGroups";
import type { AttributeDefinition, AttributeType } from "@/api/portal/hooks/attributes";
import { SEVERAL_TYPES } from "@/components/attributes/attributeFormat";
import { draftsOf, newOption, optionsInput, type OptionDraft } from "./optionDrafts";

// An attribute while it is edited (#3519).

export type Draft = Omit<AttributeInput, "options" | "merge" | "new"> & { options: OptionDraft[] };

const BLANK = { label: "", help: "", type: "text" as AttributeType, multiple: false, required: false, unit: "", currency: "", show_in_lists: false, retired: false };

export function draftOf(group: CatalogGroup, a?: AttributeDefinition): Draft {
  const { label, help, type, visibility, multiple, required, unit, currency, show_in_lists, retired } = { ...BLANK, visibility: group.visibility, ...a };
  return { label, help, type, visibility, multiple, required, unit, currency, show_in_lists, retired, options: a ? draftsOf(a.options) : [newOption(), newOption()] };
}

export const isNumber = (type: AttributeType) => type === "number" || type === "whole_number";

/** What is saved: only what its type has. */
export function inputOf({ options, ...d }: Draft): AttributeInput {
  return {
    ...d,
    label: d.label.trim(),
    help: d.help.trim(),
    multiple: d.multiple && SEVERAL_TYPES.includes(d.type),
    unit: isNumber(d.type) ? d.unit.trim() : "",
    currency: d.type === "money" ? d.currency : "",
    ...(d.type === "choice" ? optionsInput(options) : { options: [] }),
  };
}
