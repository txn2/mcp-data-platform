import * as React from "react";
import { useQuery } from "@tanstack/react-query";
import { Upload } from "lucide-react";

import { readFile, type FileFacts, type FileKind } from "@/api/admin/hooks/connectionEditor";
import { Status } from "@/components/ui/status";
import { TextAreaField } from "@/components/ui/text-field";
import { PickFiles } from "@/components/ui/upload-area";
import { toast } from "@/lib/toast";
import { useDebounced } from "@/lib/useDebounced";
import { plural, sayDate } from "@/lib/values";
import { textOf } from "./config";
import { useEditor } from "./context";

const LARGEST = 1024 * 1024;

/** Reads a chosen text file. One that is too large for a key or a certificate is said and left alone. */
export function TextFileButton({ children, accept, onText }: { children: React.ReactNode; accept: string; onText: (text: string) => void }) {
  return (
    <PickFiles
      accept={accept}
      onFiles={([picked]) => {
        if (!picked?.file) return;
        if (picked.size > LARGEST) toast({ text: `${picked.name} is too large for a key or a certificate.` });
        else void picked.file.text().then(onText);
      }}
    >
      <Upload aria-hidden />{children}
    </PickFiles>
  );
}

/** What the server read in a certificate or a key, asked once the typing has paused. Not kept after the page is left. */
export function useFileFacts(kind: FileKind, text: string): FileFacts | undefined {
  const settled = useDebounced(text.trim(), 400);
  const { data } = useQuery({ queryKey: ["connection-editor", "file", kind, settled], queryFn: () => readFile(kind, settled), enabled: settled !== "", gcTime: 0, staleTime: Infinity });
  return settled === text.trim() ? data : undefined;
}

const DAY = 86_400_000;
const SOON = 30;

/** "CN=shop,O=Example" reads "shop". */
const nameIn = (subject = "") => /(?:^|,\s*)CN=([^,]+)/.exec(subject)?.[1] ?? subject;

function sayEnd(end: string): { tone: "ok" | "warn" | "bad"; text: string } {
  const days = Math.ceil((new Date(end).getTime() - Date.now()) / DAY);
  if (days <= 0) return { tone: "bad", text: `Expired on ${sayDate(new Date(end))}` };
  return days <= SOON ? { tone: "warn", text: `Works until ${sayDate(new Date(end))}, ${plural(days, "more day")}` } : { tone: "ok", text: `Works until ${sayDate(new Date(end))}` };
}

/** What a certificate says of itself. */
function CertificateFacts({ facts }: { facts: FileFacts }) {
  if (!facts.ok || !facts.not_after) return null;
  const { tone, text } = sayEnd(facts.not_after);
  const several = (facts.certificates ?? 1) > 1 && `${facts.certificates} certificates are in it`;
  return <Status tone={tone} word={text} why={[`made for ${nameIn(facts.subject)} by ${nameIn(facts.issuer)}`, several].filter(Boolean).join(", ")} />;
}

/** Marks a private key in the field of the certificate, before anything is sent. */
export const wrongCertificate = (text: string): string =>
  /PRIVATE KEY/.test(text) ? "This is a private key. It belongs in the field below."
    : /-----BEGIN CERTIFICATE-----[^]*-----END CERTIFICATE-----/.test(text) ? ""
      : "This is not a certificate in PEM form. It starts with -----BEGIN CERTIFICATE-----.";

export function wrongKey(text: string): string {
  if (/ENCRYPTED/.test(text)) return "This key has a password of its own. Enter a key without one.";
  return /^-----BEGIN [A-Z ]*PRIVATE KEY-----[^]*-----END [A-Z ]*PRIVATE KEY-----$/.test(text.trim()) ? "" : "This is not a private key in PEM form. It starts with -----BEGIN PRIVATE KEY-----.";
}

/** A certificate: a file, or its text. It says who it is for and how long it works. */
export function CertificateOf({ k, label, help, required, missing }: { k: string; label: string; help: string; required?: boolean; missing?: string }) {
  const { config, set } = useEditor();
  const text = textOf(config, k);
  const facts = useFileFacts("certificate", wrongCertificate(text) ? "" : text);
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
      <TextAreaField
        className="w-full" label={label} help={help} required={required} missing={missing} rows={4} code value={text} onChange={(v) => set({ [k]: v })}
        check={(v) => wrongCertificate(v) || (facts?.ok === false ? (facts.reason ?? "This certificate cannot be read.") : "")}
      />
      <TextFileButton accept=".pem,.crt,.cer,.txt" onText={(v) => set({ [k]: v })}>Choose a file<span className="sr-only">: {label}</span></TextFileButton>
      {facts && <CertificateFacts facts={facts} />}
    </div>
  );
}
