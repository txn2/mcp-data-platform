import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { FormFold } from "@/components/ui/form-fold";
import { DurationField } from "@/components/ui/quantity-field";
import { TextField } from "@/components/ui/text-field";
import { methodName, SIGNED } from "../senders";
import { wrongHeader, wrongPattern, wrongSigned } from "./checks";
import { useSourceEditor } from "./context";
import { USUAL, type DraftAuth } from "./draft";
import { PathField } from "./parts";

const WEEK = 604_800;
const PLACES = { timestamp: ["the time", "{timestamp}"], signature: ["the signature", "{signature}"], id: ["the ID", "{id}"], body: ["the body", "{body}"] } as const;

/** Puts a part that the portal fills in at the end of a text. */
function Insert({ parts, value, onChange }: { parts: (keyof typeof PLACES)[]; value: string; onChange: (value: string) => void }) {
  return (
    <div className="flex flex-wrap items-center gap-x-3">
      <span className="text-xs text-muted-foreground">Insert</span>
      {parts.map((part) => <Button key={part} type="button" variant="link" className="px-0" disabled={value.includes(PLACES[part][1])} onClick={() => onChange(value + PLACES[part][1])}>{PLACES[part][0]}</Button>)}
    </div>
  );
}

type Layout = "text" | "stripe" | "pattern";
const LAYOUTS: { value: Layout; label: string }[] = [{ value: "text", label: "The signature" }, { value: "stripe", label: "Time and signature, as Stripe does" }, { value: "pattern", label: "Another layout" }];
export const layoutOf = (a: DraftAuth): Layout => (a.header_format === "stripe" ? "stripe" : typeof a.header_pattern === "string" ? "pattern" : "text");
const withLayout = (layout: Layout): Partial<DraftAuth> => ({
  header_format: layout === "stripe" ? "stripe" : undefined, header_pattern: layout === "pattern" ? "" : undefined, prefix: undefined,
  ...(layout === "stripe" ? { signed: undefined, timestamp_header: undefined, timestamp_path: undefined, id_header: undefined } : {}),
});

const TEMPLATE = "template";
const SIGNED_LIST = [["body", "The body"], ["timestamp.body", "Time, dot, body"], ["id.timestamp.body", "ID, dot, time, dot, body"], [TEMPLATE, "Something else"]].map(([value, label]) => ({ value: value!, label: label! }));
const signedOf = (a: DraftAuth) => (a.signed === undefined ? "body" : (a.signed ?? "") in SIGNED ? a.signed! : TEMPLATE);
const needsId = (a: DraftAuth) => (a.signed ?? "").includes("id.") || (a.signed ?? "").includes("{id}");

type TimeAt = "none" | "header" | "body";
const TIMES: { value: TimeAt; label: string }[] = [{ value: "none", label: "There is none" }, { value: "header", label: "In a header" }, { value: "body", label: "In the body" }];
const timeOf = (a: DraftAuth): TimeAt => (typeof a.timestamp_header === "string" ? "header" : typeof a.timestamp_path === "string" ? "body" : "none");
const inHeader = (a: DraftAuth) => layoutOf(a) === "stripe" || Boolean(a.header_pattern?.includes("{timestamp}"));

/** "In X-Signature, SHA-256, hex. Signed: time, dot, body." */
export function saySignature(a: DraftAuth): string {
  const where = a.signature_header ? `In ${a.signature_header}` : "No header yet";
  const method = a.mode === "ed25519" ? "" : `, ${methodName(a.algorithm ?? undefined)}`;
  const signed = SIGNED_LIST.find((s) => s.value === signedOf(a) && s.value !== TEMPLATE)?.label.toLowerCase() ?? a.signed;
  const what = layoutOf(a) === "stripe" ? "Signed as Stripe does." : `Signed: ${signed || "something else"}.`;
  return `${where}${method}, ${a.encoding === "base64" ? "Base64" : "hex"}. ${what}`;
}

const METHODS = ["sha256", "sha1", "sha512"].map((value) => ({ value, label: methodName(value) }));

/** What stands in the header beside the signature. */
function LayoutFields() {
  const { draft: { auth: a }, auth } = useSourceEditor();
  const layout = layoutOf(a);
  const pattern = a.header_pattern ?? "";
  const withPattern = (v: string) => auth({ header_pattern: v, ...(v.includes("{timestamp}") ? { timestamp_header: undefined, timestamp_path: undefined } : {}) });
  return (
    <>
      <ListField label="What is in this header" required options={LAYOUTS} value={layout} onChange={(v) => auth(withLayout(v as Layout))} />
      {layout === "text" && <TextField label="Text before the signature" max={60} example="sha256=" code value={a.prefix ?? ""} onChange={(v) => auth({ prefix: v })} />}
      {layout === "pattern" && (
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
          <TextField label="Layout of the header" required max={200} example="{timestamp}|{signature}" missing="Type the layout." code check={wrongPattern} value={pattern} onChange={withPattern} />
          <Insert parts={["timestamp", "signature"]} value={pattern} onChange={withPattern} />
        </div>
      )}
      <ListField label="Method" required options={METHODS} value={a.algorithm ?? "sha256"} onChange={(v) => auth({ algorithm: v })} />
    </>
  );
}

/** The header that the signature is in, and how it is written there. */
function HeaderFields() {
  const { draft: { auth: a }, auth } = useSourceEditor();
  const hmac = a.mode === "hmac";
  return (
    <>
      <TextField label="Header with the signature" required max={200} example="X-Signature" missing="Type the name of the header, or paste an example request." code check={wrongHeader} value={a.signature_header ?? ""} onChange={(v) => auth({ signature_header: v })} />
      {hmac && <LayoutFields />}
      <ListField label="The signature is written in" required options={[{ value: "hex", label: "Hex: 0 to 9 and a to f" }, { value: "base64", label: "Base64" }]} value={a.encoding ?? "hex"} onChange={(v) => auth({ encoding: v })} />
      {hmac && <ListField label="The secret is" required options={[{ value: "text", label: "Used as it is written" }, { value: "base64", label: "Base64, decoded first" }]} value={a.secret_encoding || "text"} onChange={(v) => auth({ secret_encoding: v === "text" ? undefined : v })} />}
    </>
  );
}

/** What the sender signs. */
function SignedField() {
  const { draft: { auth: a }, auth } = useSourceEditor();
  const signed = signedOf(a);
  const text = a.signed ?? "";
  // One with the time in it needs a place where the time is.
  const choose = (v: string) => auth({ signed: v === TEMPLATE ? "" : v, ...(v.includes("timestamp") && timeOf(a) === "none" && !inHeader(a) ? { timestamp_header: "" } : {}) });
  return (
    <>
      <ListField label="What is signed" required options={SIGNED_LIST} value={signed} onChange={choose} />
      {signed === TEMPLATE && (
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
          <TextField label="Signed text" required max={200} example="v0:{timestamp}:{body}" missing="Type the signed text." code check={wrongSigned} value={text} onChange={(v) => auth({ signed: v })} />
          <Insert parts={["id", "timestamp", "body"]} value={text} onChange={(v) => auth({ signed: v })} />
        </div>
      )}
      {needsId(a) && <TextField label="Header with the ID" required max={200} example="X-Request-Id" missing="Type the name of the header with the ID." code check={wrongHeader} value={a.id_header ?? ""} onChange={(v) => auth({ id_header: v })} />}
    </>
  );
}

const NO_TIME = "The time is a part of what is signed. Say where it is.";

/** Where the time of sending is, when it is not in the header with the signature. */
function TimeFields() {
  const { draft: { auth: a }, auth } = useSourceEditor();
  const time = timeOf(a);
  const missing = time === "none" && a.signed?.includes("timestamp");
  return (
    <>
      <ListField label="Where the time is" required options={TIMES} value={time} error={missing ? NO_TIME : undefined} onChange={(v) => auth({ timestamp_header: v === "header" ? "" : undefined, timestamp_path: v === "body" ? "" : undefined })} />
      {time === "header" && <TextField label="Header with the time" required max={200} example="X-Timestamp" missing="Type the name of the header with the time." code check={wrongHeader} value={a.timestamp_header ?? ""} onChange={(v) => auth({ timestamp_header: v })} />}
      {time === "body" && <PathField label="Field with the time" required missing="Choose the field with the time." value={a.timestamp_path} onChange={(v) => auth({ timestamp_path: v ?? "" })} />}
    </>
  );
}

/** How the sender signs its requests. Found from an example, so it is folded away. */
export function SignaturePart() {
  const { draft: { auth: a }, auth } = useSourceEditor();
  const stripe = layoutOf(a) === "stripe";
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1 border-t pt-4">
      <h3 className="text-base font-semibold">Signature</h3>
      <p className="text-xs wrap-anywhere text-muted-foreground">{saySignature(a)}{!a.signature_header && " Paste an example request below, and the portal finds the settings."}</p>
      <FormFold label="Settings of the signature">
        <HeaderFields />
        {!stripe && <SignedField />}
        {!inHeader(a) && <TimeFields />}
        {(inHeader(a) || timeOf(a) !== "none") && (
          <DurationField
            label="Refuse requests older than" required min={1} max={WEEK} units={["s", "m", "h"]} example="5 minutes" help="So that nobody can send an old request again."
            value={a.tolerance_seconds === null ? null : a.tolerance_seconds || USUAL.tolerance_seconds} onChange={(v) => auth({ tolerance_seconds: v })}
          />
        )}
      </FormFold>
    </div>
  );
}
