import { useEffect, useRef, useState } from "react";

import { refusedField } from "@/api/changes";
import { useStartImport, type DataHubImport } from "@/api/admin/hooks/catalogImports";
import { useNothingScanned } from "@/api/admin/hooks/catalogScans";
import { RadioField } from "@/components/ui/choice-field";
import { SecretField } from "@/components/ui/secret-field";
import { TextField } from "@/components/ui/text-field";
import { messageOf, SmallForm } from "@/pages/knowledge/parts/sending";
import { bare } from "./words";

const ADDRESS_MOST = 2000;

/** What is wrong with an address, or "". */
export function addressProblem(typed: string): string {
  try {
    const url = new URL(typed.trim());
    if (url.username || url.password) return "Type the address without a name and a password.";
    if (/^https?:$/.test(url.protocol) && url.hostname) return "";
  } catch {
    // Said below, as for every other text that is no address.
  }
  return "Type a full address that starts with https:// or http://.";
}

type Which = "configured" | "other";
/** Which field the server refused, and why. */
type Refused = { field: string; why: string } | null;

function Other({ url, token, refused, onUrl, onToken }: { url: string; token: string; refused: Refused; onUrl: (v: string) => void; onToken: (v: string) => void }) {
  const said = (field: string) => (refused?.field === field ? refused.why : undefined);
  return (
    <div className="grid gap-4">
      <TextField label="Address of DataHub" required missing="Type the address." help="The address of its server for programs (GMS). It often ends in 8080." max={ADDRESS_MOST} example="https://datahub.example.com:8080" value={url} onChange={onUrl} check={addressProblem} error={said("datahub-address")} />
      <SecretField label="Access token" required missing="Type a token." help="A personal access token from the settings of DataHub. It is used for this import only and is not saved." stored={false} value={token} onChange={(v) => onToken(v ?? "")} error={said("datahub-token")} />
    </div>
  );
}

/** Brings the reader to what the server refused. */
function useGoTo(refused: Refused) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!refused) return;
    const find = (what: string) => box.current?.querySelector<HTMLElement>(what);
    (find("input[aria-invalid=true]:not([type=radio])") ?? find("input:checked"))?.focus();
  }, [refused]);
  return box;
}

function useImportForm({ configured, like, onStarted }: Omit<FormProps, "onClose">) {
  const again = like && like.source_url !== configured ? like.source_url : "";
  const [which, setWhich] = useState<Which>(configured && !again ? "configured" : "other");
  const [url, setUrl] = useState(again);
  const [token, setToken] = useState("");
  const [refused, setRefused] = useState<Refused>(null);
  const start = useStartImport();
  const change = <V,>(set: (value: V) => void) => (value: V) => { setRefused(null); set(value); };
  const send = async () => {
    setRefused(null);
    try {
      const { id } = await start(which === "configured" ? {} : { url: url.trim(), token });
      return () => onStarted(id);
    } catch (error) {
      const field = refusedField(error);
      if (!field) throw error;
      setRefused({ field, why: messageOf(error) });
      return "stay";
    }
  };
  return { which, url, token, refused, send, dirty: token !== "" || url !== again, onWhich: change(setWhich), onUrl: change(setUrl), onToken: change(setToken) };
}

function WhatComes() {
  const nothingScanned = useNothingScanned();
  return (
    <p className="border-t pt-3 text-muted-foreground">
      {nothingScanned
        ? <><b>No connection was scanned yet.</b> Tables that are not in the catalog are left out. Scan the connections first.</>
        : "Descriptions, tags, owners, glossary, domains and links between tables are copied. What was changed in this portal is kept. DataHub links in pages and memories change to lead here."}
    </p>
  );
}

interface FormProps {
  configured?: string;
  /** The import that is done again. */
  like?: DataHubImport;
  onStarted: (id: string) => void;
  onClose: () => void;
}

/** Starts an import from the DataHub in the configuration, or from another one (#3456). */
export function ImportForm({ onClose, ...props }: FormProps) {
  const { configured } = props;
  const { which, refused, send, dirty, onWhich, ...form } = useImportForm(props);
  const box = useGoTo(refused);
  const ofConfigured = which === "configured";
  const other = <Other {...form} refused={ofConfigured ? null : refused} />;
  return (
    <SmallForm title="Import from DataHub" dirty={dirty} label="Import" doing="Starting…" failed="The import was not started" say={(error) => `${messageOf(error)}${dirty ? " Everything you typed is still here." : ""}`} onSend={send} onClose={onClose}>
      <div ref={box} className="grid gap-4">
        {configured
          ? (
            <RadioField<Which>
              label="Which DataHub"
              required
              value={which}
              onChange={onWhich}
              error={ofConfigured ? refused?.why : undefined}
              options={[{ value: "configured", label: "The one in the configuration", help: <><bdi>{bare(configured)}</bdi>. The portal has its token.</> }, { value: "other", label: "Another one", help: "You need its address and a token." }]}
              under={{ other }}
            />
          )
          : other}
        <WhatComes />
      </div>
    </SmallForm>
  );
}
