import { SegmentField } from "@/components/ui/choice-field";
import { useSourceEditor } from "./context";
import { Card, PathField } from "./parts";
import { sayPath, valueAt } from "./paths";

const REQUEST = "What is in one request?";
const ID = "If the same event comes twice, it is kept once.";

/** The words for what comes in at once. */
function wordsOf(kind: string, notify: boolean): { what: string; noId: string; has: string } {
  if (kind === "http") return { what: REQUEST, noId: "Without a choice, two events with the same content count as one.", has: "" };
  return notify
    ? { what: "What is in one notification?", noId: "Without a choice, every notification counts as an event of its own.", has: "Notifications have" }
    : { what: "What is in one row?", noId: "Without a choice, the portal uses the number of the row.", has: "A row has" };
}

/** How a request, a row or a notification is taken apart into events. */
export function EventsCard() {
  const { kind, draft, config, example } = useSourceEditor();
  const { split, event_id_path: id, event_type_path: type, key_path: key } = draft.config;
  const list = typeof split === "string";
  const words = wordsOf(kind, draft.config.postgres?.mode === "notify");
  // The first part of a row or a notification is always the same, so a wrong one is known.
  const unknown = (path: string | null | undefined) => (words.has && !list && path && valueAt(example?.body, path.split(/(?=[.[])/).slice(0, 2).join("")) === undefined ? `${words.has} no field ${sayPath(path)}. Choose another one.` : undefined);
  const field = { inEntry: list };
  return (
    <Card title="Events">
      {kind === "http" && !example?.body && <p className="text-xs text-muted-foreground">Paste an example request, and you can choose the fields from it. You can also type a path, such as order.id.</p>}
      <SegmentField label={words.what} required value={list ? "list" : "one"} options={[{ value: "one", label: "One event" }, { value: "list", label: "A list of events" }]} onChange={(v) => config({ split: v === "list" ? "" : undefined })} />
      {list && <PathField label="Where the list is" list required missing="Choose the list." value={split} onChange={(path) => config({ split: path ?? "" })} />}
      <PathField {...field} label="ID of the event" help={`${ID} ${words.noId}`} error={unknown(id)} value={id} onChange={(path) => config({ event_id_path: path })} />
      <PathField {...field} label="Kind of event" help="Such as “order paid”. It gets a column of its own." error={unknown(type)} value={type} onChange={(path) => config({ event_type_path: path })} />
      <PathField {...field} label="What it is about" help="Such as the number of the customer. Then you can ask for only the newest event of each customer." error={unknown(key)} value={key} onChange={(path) => config({ key_path: path })} />
    </Card>
  );
}
