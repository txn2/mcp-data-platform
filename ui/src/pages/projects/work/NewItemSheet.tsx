import { useState } from "react";
import { SheetButtons } from "../parts";

import { toastWithUndo, undoChange } from "@/api/changes";
import { useNewItem, useWorkRefresh, type Epic, type WorkItem } from "@/api/portal/hooks/work";
import { useNewAttributes, useWorkGroups } from "@/components/attributes/NewAttributes";
import { DateField } from "@/components/ui/date-field";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { afterEpic, QuickDays, startAfter } from "./DeskSheets";
import { epicItem, epicSource } from "./epicSource";
import { usePeople } from "./usePeople";
import { isShut, TEXT_MAX, TITLE_MAX } from "./workWords";

export interface ItemStart {
  title?: string;
  text?: string;
  epic?: string;
}

interface Item {
  title: string;
  text: string;
  who: string | null;
  begin: string;
  due: string;
  epic: string | null;
}
const KEYS = ["title", "text", "who", "begin", "due", "epic"] as const;
const toMake = (i: Item) => ({ title: i.title.trim(), text: i.text.trim() || undefined, epic: i.epic ?? undefined, assignee: i.who ?? undefined, start: i.begin || undefined, due: i.due || undefined });

/** Adds a work item without leaving the page (#3318). */
export function NewItemSheet({ project, epics, start, hides, onClose, onMade }: {
  project: string;
  epics: Epic[];
  start?: ItemStart;
  hides?: (item: WorkItem) => boolean;
  onClose: () => void;
  onMade?: (item: WorkItem) => void;
}) {
  const [first] = useState<Item>(() => ({ title: "", text: "", who: null, begin: "", due: "", epic: null, ...start }));
  const [item, setItem] = useState(first);
  const put = (more: Partial<Item>) => setItem((was) => ({ ...was, ...more }));
  // The epics may arrive after the window has opened.
  const epic = item.epic ?? epics.find((e) => e.perpetual && !isShut(e))?.id ?? null;
  const setDue = (due: string) => put({ due });
  const { source } = usePeople(project);
  const make = useNewItem(project);
  const refresh = useWorkRefresh();
  const own = useNewAttributes(useWorkGroups(project, "work_item"), make.error);
  const after = item.due && afterEpic(epics.find((e) => e.id === epic))(item.due);

  const send = () =>
    make.mutate({ ...toMake({ ...item, epic }), ...own.sent() }, {
      onSuccess: (made) => {
        onClose();
        toastWithUndo(`${made.reference} created${hides?.(made) ? ". It is hidden by your filters" : ""}`, made.undo && (() => undoChange(made.undo!)), () => void refresh(project), "Work item removed");
        onMade?.(made);
      },
    });

  return (
    <Sheet
      open
      onClose={onClose}
      title="New work item"
      dirty={own.touched || KEYS.some((k) => item[k] !== first[k])}
      busy={make.isPending}
      onSubmit={send}
      failure={own.failure("The work item could not be created", " Your entries are kept.")}
      footer={<SheetButtons busy={make.isPending} doing="Creating…" onClose={onClose}>Create work item</SheetButtons>}
    >
      <TextField label="Title" required missing="Enter a title, such as “Order the tills”." max={TITLE_MAX} example="Order the tills" value={item.title} onChange={(title) => put({ title })} />
      <PickOneField label="Assignee" empty="Unassigned" source={source} value={item.who} onChange={(who) => put({ who })} />
      <div className="grid gap-2">
        <div className="grid gap-4 md:grid-cols-2">
          <DateField label="Start" value={item.begin} onChange={(begin) => put({ begin })} check={startAfter(item.due)} />
          <DateField label="Due" value={item.due} onChange={setDue} />
        </div>
        <QuickDays onChoose={setDue} />
        {after && <p role="status" className="text-warn">{after}</p>}
      </div>
      <PickOneField label="Epic" required missing="Select an epic." help="An epic groups related work items. Use “Ongoing work” if no other epic applies." source={epicSource(epics, { adding: true })} known={epics.map((e) => epicItem(e))} value={epic} onChange={(id) => put({ epic: id })} />
      <TextAreaField label="Description" help="You can add images and tables later on the page of the work item." max={TEXT_MAX} value={item.text} onChange={(text) => put({ text })} />
      {own.fields}
    </Sheet>
  );
}
