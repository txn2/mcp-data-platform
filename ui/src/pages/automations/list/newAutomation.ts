import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { FileCode, Workflow } from "lucide-react";

import { findAutomations, useCreateAutomation, useNameCheck, type NameAnswer } from "@/api/automations/list";
import { templatesQuery } from "@/api/automations/templates";
import type { ListedAutomation } from "@/api/automations/types";
import type { PickItem, PickSource } from "@/lib/picker";
import { slugOf, titleOf, whyNot } from "../words";

// What the sheet for a new automation holds, and what it sends.

export type Start = "empty" | "template" | "copy";

const copyItem = (a: Pick<ListedAutomation, "id" | "name" | "display_name">): PickItem => ({ id: a.id, name: titleOf(a), detail: a.name, icon: Workflow });

/** A library is not copied. */
export const COPIES: PickSource = {
  word: ["automation", "automations"],
  placeholder: "Search automations",
  search: async (q, signal) => {
    const found = await findAutomations(q, signal);
    return { items: found.items.filter((a) => !a.library).map(copyItem), total: found.total };
  },
};

/** The finished scripts that vendors of connected systems offer. */
export function useTemplateSource() {
  const { data } = useQuery(templatesQuery);
  return useMemo(() => {
    const items = (data?.templates ?? []).map((t) => ({ id: `${t.catalog}/${t.name}`, name: t.name, detail: t.description, group: t.vendor || t.catalog, icon: FileCode }));
    return { none: data !== undefined && items.length === 0, source: { word: ["template", "templates"], placeholder: "Search templates", items } as PickSource };
  }, [data]);
}

interface Drafted {
  start: Start;
  template: PickItem | null;
  copied: PickItem | null;
  name: string;
  text: string;
}

export const pathIn = (id: string) => id.split("/").map(encodeURIComponent).join("/");

const asked = ({ start, template, copied, name, text }: Drafted) => ({
  display_name: name.trim(),
  description: text.trim(),
  start_with: start === "copy" ? ("copy" as const) : ("empty" as const),
  copy_of: start === "copy" ? copied?.id : undefined,
  template: start === "template" && template ? pathIn(template.id) : undefined,
});

interface Refused {
  status?: number;
  message?: string;
}

/** What the server refused: the name, which is said in its field, or everything else. */
function refusal(failure: Refused | null) {
  if (!failure) return {};
  const aboutName = failure.status === 400 && /name/i.test(failure.message ?? "");
  return aboutName ? { refusedName: whyNot(failure) } : { failure: whyNot(failure) };
}

const sayTaken = (answer: NameAnswer | undefined) => (answer?.available === false ? (answer.reason ?? "This name is taken. Choose another name.") : "");
const touched = ({ name, text, template, copied }: Drafted, copyOf?: CopyOf) => Boolean(name || text || template || (copied && !copyOf));

export type CopyOf = Pick<ListedAutomation, "id" | "name" | "display_name">;

/** The answers of the sheet, whether the name is free, and what the server refused. */
export function useNewAutomation(copyOf?: CopyOf) {
  const [draft, setDraft] = useState<Drafted>({ start: copyOf ? "copy" : "empty", template: null, copied: copyOf ? copyItem(copyOf) : null, name: "", text: "" });
  const { name } = draft;
  const check = useNameCheck("/scripts/name-available", { name: name.trim() });
  const create = useCreateAutomation();
  return {
    draft,
    set: (change: Partial<Drafted>) => setDraft((was) => ({ ...was, ...change })),
    dirty: touched(draft, copyOf),
    code: check.data?.name ?? slugOf(name),
    taken: sayTaken(check.data),
    ...(refusal(create.error as Refused | null) as { refusedName?: string; failure?: string }),
    busy: create.isPending,
    send: (done: (id: string) => void) => create.mutate(asked(draft), { onSuccess: (made) => done(made.id) }),
  };
}
