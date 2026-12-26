import * as React from "react";

import { useAddCatalog, type NewCatalog, type OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { refusedField } from "@/api/changes";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import { NameFields, type Names } from "./names";
import { isRead, nextStep, useReading, WhereFields } from "./reading";
import { fullName, inQuotes } from "./words";

const EMPTY: Names = { name: "", version: "", id: null };
const FIELDS = ["name", "version", "id"];

const said = (c: OneCatalog) => `${inQuotes(fullName(c))} was added. ${c.descriptions === 0 ? "Next, add an API description." : "You can now choose it in a connection."}`;

/** Which field the server refused, and the sentence for the rest. */
export function refusalOf(error: Error | null, what: string) {
  const field = refusedField(error);
  if (error && FIELDS.includes(field)) return { refused: { field, text: error.message } };
  return { failure: error ? `${what}: ${error.message}` : undefined };
}

/** Adds an API: the portal reads its description first and fills in what it finds there. */
export function AddCatalog({ onClose, onAdded }: { onClose: () => void; onAdded: () => void }) {
  const reading = useReading();
  const [names, setNames] = React.useState(EMPTY);
  const [description, setDescription] = React.useState("");
  const add = useAddCatalog(said);
  const read = isRead(reading);
  const { refused, failure } = refusalOf(add.error, "The API could not be added");

  const fillIn = () => reading.start((told) => setNames((n) => ({
    ...n,
    name: n.name || (told.title ?? "").replace(/ API$/, "").slice(0, 200),
    version: n.version || (told.version ?? "").slice(0, 100),
  })));
  const save = () => {
    const input: NewCatalog = { name: names.name.trim(), version: names.version.trim(), description: description.trim(), ...(names.id && { id: names.id.trim() }), ...(reading.found && { api_description: reading.found.source }) };
    add.mutate(input, { onSuccess: onAdded });
  };
  const typed = reading.typed || names !== EMPTY || description !== "";
  return (
    <Sheet
      open
      title="Add API"
      onClose={onClose}
      dirty={typed}
      busy={add.isPending}
      onSubmit={() => (read ? save() : void fillIn())}
      failure={failure ?? reading.failure}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={(add.isPending && "Adding…") || (reading.reading && "Reading…")}>{nextStep(reading, "Add")}</Button></>}
    >
      <WhereFields reading={reading} later />
      {read && (
        <>
          <NameFields value={names} refused={refused} onChange={(next) => { setNames(next); if (add.isError) add.reset(); }} />
          <TextAreaField label="Description" max={2000} help="What the API is used for." value={description} onChange={setDescription} />
        </>
      )}
    </Sheet>
  );
}
