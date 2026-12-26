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
    if (url.username || url.password) return "Enter the address without a username and password.";
    if (/^https?:$/.test(url.protocol) && url.hostname) return "";
  } catch {
    // Said below, as for every other text that is no address.
  }
  return "Enter a full address that starts with https:// or http://.";
}

type Which = "configured" | "other";
/** Which field the server refused, and why. */
type Refused = { field: string; why: string } | null;

function Other({ url, token, refused, onUrl, onToken }: { url: string; token: string; refused: Refused; onUrl: (v: string) => void; onToken: (v: string) => void }) {
  const said = (field: string) => (refused?.field === field ? refused.why : undefined);
  return (
    <div className="grid gap-4">
      <TextField label="DataHub address" required missing="Enter the address." help="The address of the metadata service (GMS). The port is often 8080." max={ADDRESS_MOST} example="https://datahub.example.com:8080" value={url} onChange={onUrl} check={addressProblem} error={said("datahub-address")} />
      <SecretField label="Access token" required missing="Enter a token." help="A personal access token from the DataHub settings. It is used only for this import and is not saved." stored={false} value={token} onChange={(v) => onToken(v ?? "")} error={said("datahub-token")} />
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
        ? <><b>No connections have been scanned yet.</b> Tables that are not in the catalog are skipped. Scan the connections first.</>
        : "Imports descriptions, tags, owners, the glossary, domains and lineage. Changes made in this portal are kept. DataHub links in pages and memories are updated to point to this catalog."}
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
    <SmallForm title="Import from DataHub" dirty={dirty} label="Import" doing="Starting…" failed="The import could not be started" say={(error) => `${messageOf(error)}${dirty ? " Your entries are still here." : ""}`} onSend={send} onClose={onClose}>
      <div ref={box} className="grid gap-4">
        {configured
          ? (
            <RadioField<Which>
              label="Source"
              required
              value={which}
              onChange={onWhich}
              error={ofConfigured ? refused?.why : undefined}
              options={[{ value: "configured", label: "DataHub from the configuration", help: <><bdi>{bare(configured)}</bdi>. The token is set in the configuration.</> }, { value: "other", label: "Other DataHub", help: "Requires the address and an access token." }]}
              under={{ other }}
            />
          )
          : other}
        <WhatComes />
      </div>
    </SmallForm>
  );
}
