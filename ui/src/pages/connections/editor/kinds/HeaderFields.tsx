import { useState } from "react";
import { FileText, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import type { PickItem } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { HIDDEN, storedSecret } from "../../settingNames";
import { SET_AT_EACH_REQUEST } from "../auth/checks";
import { signingHeaders } from "../auth/hmac";
import { textOf, without, type Headers } from "../config";
import { useEditor, type Editor } from "../context";
import { Group } from "../fields";
import { SecretOf } from "../SecretOf";

const USUAL: PickItem[] = [
  ["X-Client-Id", "Client ID"], ["X-Api-Version", "API version"], ["Accept-Language", "Response language"],
  ["X-Tenant-Id", "Tenant"], ["User-Agent", "Name of the client program"],
].map(([name = "", detail]) => ({ id: name, name, detail, icon: FileText }));

/** The headers that signing in sets by itself. */
function signInHeaders({ way, config }: Pick<Editor, "way" | "config">): string[] {
  if (way === "apikey") return textOf(config, "api_key_placement") === "query" ? [] : [textOf(config, "api_key_header").trim() || "X-API-Key"];
  if (way === "session") return [textOf(config, "session_token_header").trim() || "Authorization"];
  return way === "hmac" ? signingHeaders(config) : [];
}

/** The headers of AWS that name an operation, which a connection may fix. */
const AWS_OPERATION = ["x-amz-target", "x-amz-invocation-type"];

/** Why a header cannot be set here, or "". */
export function wrongHeaderName(name: string, editor: Pick<Editor, "way" | "config">): string {
  const lower = name.toLowerCase();
  if (lower === "authorization") return "Authorization is set by the authentication method.";
  if ((editor.way === "aws" && lower.startsWith("x-amz-") && !AWS_OPERATION.includes(lower)) || signInHeaders(editor).some((h) => h.toLowerCase() === lower)) return "This header is set by the authentication method.";
  return SET_AT_EACH_REQUEST.test(name) ? `${name} is set automatically.` : "";
}

const headersOf = (editor: Editor) => (editor.config.static_headers ?? {}) as Headers;
const typed = (text: string): PickItem | null => (/^[\w.-]+$/.test(text.trim()) ? { id: text.trim(), name: text.trim(), detail: "Entered", icon: FileText } : null);

/** One header whose value is entered here. */
function OpenHeader({ name, onRemove }: { name: string; onRemove: () => void }) {
  const editor = useEditor();
  const wrong = wrongHeaderName(name, editor);
  return (
    <li className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3 rounded-md border bg-background p-3">
      <div className="flex items-center justify-between gap-2">
        <code className="min-w-0 font-mono text-code font-semibold wrap-anywhere">{name}</code>
        <Button type="button" variant="outline" aria-label={`Remove header ${name}`} onClick={onRemove}>Remove</Button>
      </div>
      {wrong && <p role="alert" className="text-xs text-destructive">{wrong}</p>}
      <SecretOf k={`static_headers.${name}`} label={`Value of ${name}`} required missing="Enter a value, or remove the header." check={() => wrong} />
    </li>
  );
}

function SavedHeader({ name, value, onChange, onRemove }: { name: string; value: string; onChange: () => void; onRemove: () => void }) {
  const secret = storedSecret(value);
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-card px-3 py-2">
      <div className="min-w-0 flex-1 wrap-anywhere"><code className="font-mono text-code">{name}</code> <span className="text-xs text-muted-foreground">{secret ? `From the secret ${secret}` : "Value stored"}</span></div>
      <div className="flex gap-2">
        <Button type="button" variant="outline" aria-label={`Edit header ${name}`} onClick={onChange}>Edit</Button>
        <Button type="button" variant="outline" aria-label={`Remove header ${name}`} onClick={onRemove}>Remove</Button>
      </div>
    </li>
  );
}

function NewHeader({ onName, onCancel }: { onName: (name: string) => void; onCancel: () => void }) {
  const editor = useEditor();
  const taken = Object.keys(headersOf(editor)).map((n) => n.toLowerCase());
  const [refused, setRefused] = useState("");
  const choose = (name: string | null) => {
    if (!name) return;
    const why = taken.includes(name.toLowerCase()) ? "This header already exists." : wrongHeaderName(name, editor);
    setRefused(why);
    if (!why) onName(name);
  };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2 rounded-md border bg-background p-3">
      <PickOneField
        label="Header name" required missing="Choose or enter a header name." value={null} onChange={choose} error={refused}
        source={{ word: ["header", "headers"], placeholder: "Choose or enter a name", items: USUAL, accept: typed, oneWord: true, hint: "You can also enter another name" }}
      />
      <Button type="button" variant="link" className="justify-self-start px-0" onClick={onCancel}>Cancel</Button>
    </div>
  );
}

/** What every request has beside the sign-in, such as a client number (#3476, #3477). */
export function HeaderFields() {
  const editor = useEditor();
  const { start, set, again } = editor;
  const [open, setOpen] = useState<string[]>([]);
  const [adding, setAdding] = useState(false);
  const headers = headersOf(editor);
  const names = Object.keys(headers);
  const put = (next: Headers) => set({ static_headers: Object.keys(next).length ? next : undefined });
  const remove = (name: string) => {
    put(without(headers, [name]) as Headers);
    toast({ text: `The header ${name} was removed. It is deleted when you save.`, undo: () => put(headers) });
  };
  // A stored value goes only to the address it was saved for: after a change of the address it is asked for again.
  const isOpen = (name: string) => open.includes(name) || (headers[name] === HIDDEN ? again(`static_headers.${name}`) !== "" : headers[name] !== ((start.static_headers ?? {}) as Headers)[name]);
  return (
    <Group title="Additional headers">
      {names.length === 0 && !adding && <p className="text-muted-foreground">None. Some systems require a header, for example for a client number or a version.</p>}
      {names.length > 0 && (
        <ul className="grid grid-cols-[minmax(0,1fr)] gap-2">
          {names.map((name) => isOpen(name)
            ? <OpenHeader key={name} name={name} onRemove={() => remove(name)} />
            : <SavedHeader key={name} name={name} value={headers[name] ?? ""} onChange={() => setOpen([...open, name])} onRemove={() => remove(name)} />)}
        </ul>
      )}
      {adding
        ? <NewHeader onCancel={() => setAdding(false)} onName={(name) => { put({ ...headers, [name]: "" }); setOpen([...open, name]); setAdding(false); }} />
        : <Button type="button" variant="outline" className="justify-self-start" onClick={() => setAdding(true)}><Plus aria-hidden />Add header</Button>}
    </Group>
  );
}
