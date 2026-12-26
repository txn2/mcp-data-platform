import { useState } from "react";
import { Check } from "lucide-react";

import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { TextAreaField } from "@/components/ui/text-field";
import { Note } from "@/components/ui/say";
import { Fact, Facts } from "@/components/ui/values";
import type { PickItem } from "@/lib/picker";
import { HIDDEN } from "../../settingNames";
import { textOf, withValues } from "../config";
import { useEditor } from "../context";
import { TextOf } from "../fields";
import { TextFileButton } from "../PemOf";
import { StoredSecretField } from "../SecretOf";

const FILE = "google_service_account_json";
const SECRET = "google_service_account_secret";
const IDENTITY = "google_service_account_identity";

interface Identity {
  client_email?: string;
  project_id?: string;
  private_key_id?: string;
}

/** Whose key file it is, or what is wrong with it. Nothing of the file is repeated in the reason. */
export function readKeyFile(text: string): Identity | string {
  let file: Record<string, unknown> | null;
  try {
    file = JSON.parse(text) as Record<string, unknown> | null;
  } catch {
    return "This is not a JSON key file.";
  }
  if (file?.type !== "service_account") return "This key file is not for a service account. Download a key for a service account, not an OAuth client.";
  const missing = ["private_key", "client_email", "token_uri"].find((k) => typeof file[k] !== "string" || !file[k].trim());
  return missing ? `This key file has no ${missing}.` : file;
}

function Owner({ identity }: { identity: Identity }) {
  return (
    <Facts className="w-full">
      <Fact label="Account">{identity.client_email}</Fact>
      <Fact label="Project">{identity.project_id || "Not specified"}</Fact>
      <Fact label="Key">{identity.private_key_id || "Not specified"}</Fact>
    </Facts>
  );
}

/** Whose key it is: the stored one says it by itself, a new one is read here. */
function ownerOf(text: string, stored?: Identity): Identity | undefined {
  if (text === HIDDEN) return stored;
  const read = text ? readKeyFile(text) : "";
  return typeof read === "string" ? undefined : read;
}

function KeyText({ text }: { text: string }) {
  const { set } = useEditor();
  return (
    <TextAreaField
      className="w-full" label="Service account key file" required missing="Choose the key file, or paste its content." rows={5} code value={text} onChange={(v) => set({ [FILE]: v })}
      help="Choose the .json file from Google, or paste its content. It cannot be viewed after you save the connection." check={(v) => { const r = readKeyFile(v); return typeof r === "string" ? r : ""; }}
    />
  );
}

function KeyFile() {
  const { config, start, set, again } = useEditor();
  const why = again(FILE);
  const saved = textOf(config, FILE);
  const text = saved === HIDDEN && why ? "" : saved;
  const kept = text === HIDDEN;
  const identity = ownerOf(text, config[IDENTITY] as Identity | undefined);
  const canKeep = !kept && !why && start[FILE] === HIDDEN;
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
      {why && <div className="w-full"><Note tone="warn">{why}</Note></div>}
      {kept ? <span className="font-semibold">Service account key file</span> : <KeyText text={text} />}
      <div className="flex flex-wrap gap-2">
        <TextFileButton accept=".json,application/json" onText={(v) => set({ [FILE]: v })}>{kept ? "Replace" : "Choose file"}<span className="sr-only">: Key file</span></TextFileButton>
        {canKeep && <Button type="button" variant="link" onClick={() => set({ [FILE]: HIDDEN })}>Keep the stored file</Button>}
      </div>
      {identity && <Owner identity={identity} />}
    </div>
  );
}

const right = (name: string, what: string, does: string): PickItem => ({ id: `https://www.googleapis.com/auth/${name}`, name: `${what}: ${does}`, detail: `https://www.googleapis.com/auth/${name}`, group: what, icon: Check });
const RIGHTS = [
  right("spreadsheets", "Sheets", "read and write"), right("spreadsheets.readonly", "Sheets", "read"),
  right("drive.readonly", "Drive", "read"), right("drive", "Drive", "read and write"),
  right("calendar", "Calendar", "read and write"), right("calendar.readonly", "Calendar", "read"),
  right("gmail.send", "Gmail", "send"), right("bigquery.readonly", "BigQuery", "read"),
  right("analytics.readonly", "Analytics", "read"), right("cloud-platform", "Google Cloud", "everything"),
];
const RIGHT = /^https:\/\/(www\.googleapis\.com\/auth\/\S+|mail\.google\.com\/|www\.google\.com\/\S+)$/;
const typedRight = (text: string): PickItem | null => (RIGHT.test(text.trim()) ? { id: text.trim(), name: text.trim(), detail: "Entered", icon: Check } : null);

const MAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/** The key file of a Google service account, and what the portal may do with it. */
export function GoogleFields() {
  const { config, start, set, replace } = useEditor();
  const [picking, setPicking] = useState(SECRET in config);
  const rights = textOf(config, "oauth_scope").split(/\s+/).filter(Boolean);
  return (
    <>
      <SegmentField
        label="Source of the key file" value={picking ? "pick" : "file"} options={[{ value: "file", label: "Upload" }, { value: "pick", label: "From Secrets" }]}
        onChange={(how) => { setPicking(how === "pick"); replace(withValues(config, how === "pick" ? { [FILE]: undefined } : { [SECRET]: undefined, [FILE]: start[FILE] })); }}
      />
      {picking ? <StoredSecretField label="Secret" help="The value of the secret must be the content of the key file." value={textOf(config, SECRET)} onChange={(name) => set({ [SECRET]: name })} /> : <KeyFile />}
      <PickManyField
        label="Scopes" required missing="Choose at least one scope." help="The permissions of the portal. The account also needs these permissions in Google." value={rights} onChange={(ids) => set({ oauth_scope: ids.join(" ") })}
        known={rights.map((id) => RIGHTS.find((r) => r.id === id) ?? { id, name: id, icon: Check })}
        source={{ word: ["scope", "scopes"], placeholder: "Search scopes, for example Sheets", items: RIGHTS, accept: typedRight, oneWord: true, hint: "Or paste the URL of a Google scope" }}
      />
      <TextOf
        k="jwt_subject" label="Act as user" max={254} help="Google Workspace only. Requires domain-wide delegation, which an administrator sets up in Google. Leave empty to use the account itself."
        check={(v) => (MAIL.test(v.trim()) ? "" : "Enter a full email address, such as name@example.com.")}
      />
    </>
  );
}
