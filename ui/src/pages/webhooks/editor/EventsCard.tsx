import { SegmentField } from "@/components/ui/choice-field";
import { useSourceEditor } from "./context";
import { Card, PathField } from "./parts";
import { sayPath, valueAt } from "./paths";

const REQUEST = "Content of a request";
const ID = "If the same event is received twice, it is stored once.";

/** The words for what comes in at once. */
function wordsOf(kind: string, notify: boolean): { what: string; noId: string; has: string } {
  if (kind === "http") return { what: REQUEST, noId: "If you choose none, events with the same content are treated as the same event.", has: "" };
  return notify
    ? { what: "Content of a notification", noId: "If you choose none, each notification is treated as a new event.", has: "Notifications have" }
    : { what: "Content of a row", noId: "If you choose none, the number of the row is used.", has: "A row has" };
}

/** How a request, a row or a notification is taken apart into events. */
export function EventsCard() {
  const { kind, draft, config, example } = useSourceEditor();
  const { split, event_id_path: id, event_type_path: type, key_path: key } = draft.config;
  const list = typeof split === "string";
  const words = wordsOf(kind, draft.config.postgres?.mode === "notify");
  // The first part of a row or a notification is always the same, so a wrong one is known.
  const unknown = (path: string | null | undefined) => (words.has && !list && path && valueAt(example?.body, path.split(/(?=[.[])/).slice(0, 2).join("")) === undefined ? `${words.has} no field ${sayPath(path)}. Choose another field.` : undefined);
  const field = { inEntry: list };
  return (
    <Card title="Events">
      {kind === "http" && !example?.body && <p className="text-xs text-muted-foreground">Paste an example request to choose the fields from it. You can also enter a path, such as order.id.</p>}
      <SegmentField label={words.what} required value={list ? "list" : "one"} options={[{ value: "one", label: "One event" }, { value: "list", label: "A list of events" }]} onChange={(v) => config({ split: v === "list" ? "" : undefined })} />
      {list && <PathField label="Path of the list" list required missing="Choose the list." value={split} onChange={(path) => config({ split: path ?? "" })} />}
      <PathField {...field} label="Event ID" help={`${ID} ${words.noId}`} error={unknown(id)} value={id} onChange={(path) => config({ event_id_path: path })} />
      <PathField {...field} label="Event type" help="For example, “order paid”. The type is saved in its own column." error={unknown(type)} value={type} onChange={(path) => config({ event_type_path: path })} />
      <PathField {...field} label="Subject" help="For example, the customer number. You can then query the newest event of each customer." error={unknown(key)} value={key} onChange={(path) => config({ key_path: path })} />
    </Card>
  );
}
