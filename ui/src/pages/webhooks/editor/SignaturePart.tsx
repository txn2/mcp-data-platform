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
const PLACES = { timestamp: ["timestamp", "{timestamp}"], signature: ["signature", "{signature}"], id: ["ID", "{id}"], body: ["body", "{body}"] } as const;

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
const LAYOUTS: { value: Layout; label: string }[] = [{ value: "text", label: "Signature" }, { value: "stripe", label: "Timestamp and signature (Stripe format)" }, { value: "pattern", label: "Custom format" }];
export const layoutOf = (a: DraftAuth): Layout => (a.header_format === "stripe" ? "stripe" : typeof a.header_pattern === "string" ? "pattern" : "text");
const withLayout = (layout: Layout): Partial<DraftAuth> => ({
  header_format: layout === "stripe" ? "stripe" : undefined, header_pattern: layout === "pattern" ? "" : undefined, prefix: undefined,
  ...(layout === "stripe" ? { signed: undefined, timestamp_header: undefined, timestamp_path: undefined, id_header: undefined } : {}),
});

const TEMPLATE = "template";
const SIGNED_LIST = [["body", "Body"], ["timestamp.body", "Timestamp, dot, body"], ["id.timestamp.body", "ID, dot, timestamp, dot, body"], [TEMPLATE, "Custom"]].map(([value, label]) => ({ value: value!, label: label! }));
const signedOf = (a: DraftAuth) => (a.signed === undefined ? "body" : (a.signed ?? "") in SIGNED ? a.signed! : TEMPLATE);
const needsId = (a: DraftAuth) => (a.signed ?? "").includes("id.") || (a.signed ?? "").includes("{id}");

type TimeAt = "none" | "header" | "body";
const TIMES: { value: TimeAt; label: string }[] = [{ value: "none", label: "None" }, { value: "header", label: "In a header" }, { value: "body", label: "In the body" }];
const timeOf = (a: DraftAuth): TimeAt => (typeof a.timestamp_header === "string" ? "header" : typeof a.timestamp_path === "string" ? "body" : "none");
const inHeader = (a: DraftAuth) => layoutOf(a) === "stripe" || Boolean(a.header_pattern?.includes("{timestamp}"));

/** "In X-Signature, SHA-256, hex. Signed: timestamp, dot, body." */
export function saySignature(a: DraftAuth): string {
  const where = a.signature_header ? `In ${a.signature_header}` : "No header entered";
  const method = a.mode === "ed25519" ? "" : `, ${methodName(a.algorithm ?? undefined)}`;
  const signed = SIGNED_LIST.find((s) => s.value === signedOf(a) && s.value !== TEMPLATE)?.label.toLowerCase() ?? a.signed;
  const what = layoutOf(a) === "stripe" ? "Stripe format." : `Signed: ${signed || "custom"}.`;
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
      <ListField label="Header content" required options={LAYOUTS} value={layout} onChange={(v) => auth(withLayout(v as Layout))} />
      {layout === "text" && <TextField label="Prefix" max={60} example="sha256=" code value={a.prefix ?? ""} onChange={(v) => auth({ prefix: v })} />}
      {layout === "pattern" && (
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
          <TextField label="Header format" required max={200} example="{timestamp}|{signature}" missing="Enter the format." code check={wrongPattern} value={pattern} onChange={withPattern} />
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
      <TextField label="Signature header" required max={200} example="X-Signature" missing="Enter the name of the header, or paste an example request." code check={wrongHeader} value={a.signature_header ?? ""} onChange={(v) => auth({ signature_header: v })} />
      {hmac && <LayoutFields />}
      <ListField label="Signature encoding" required options={[{ value: "hex", label: "Hex: 0 to 9 and a to f" }, { value: "base64", label: "Base64" }]} value={a.encoding ?? "hex"} onChange={(v) => auth({ encoding: v })} />
      {hmac && <ListField label="Secret encoding" required options={[{ value: "text", label: "Plain text" }, { value: "base64", label: "Base64" }]} value={a.secret_encoding || "text"} onChange={(v) => auth({ secret_encoding: v === "text" ? undefined : v })} />}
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
      <ListField label="Signed content" required options={SIGNED_LIST} value={signed} onChange={choose} />
      {signed === TEMPLATE && (
        <div className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
          <TextField label="Format of the signed content" required max={200} example="v0:{timestamp}:{body}" missing="Enter the format of the signed content." code check={wrongSigned} value={text} onChange={(v) => auth({ signed: v })} />
          <Insert parts={["id", "timestamp", "body"]} value={text} onChange={(v) => auth({ signed: v })} />
        </div>
      )}
      {needsId(a) && <TextField label="ID header" required max={200} example="X-Request-Id" missing="Enter the name of the ID header." code check={wrongHeader} value={a.id_header ?? ""} onChange={(v) => auth({ id_header: v })} />}
    </>
  );
}

const NO_TIME = "The timestamp is part of the signed content. Choose where it is sent.";

/** Where the time of sending is, when it is not in the header with the signature. */
function TimeFields() {
  const { draft: { auth: a }, auth } = useSourceEditor();
  const time = timeOf(a);
  const missing = time === "none" && a.signed?.includes("timestamp");
  return (
    <>
      <ListField label="Location of the timestamp" required options={TIMES} value={time} error={missing ? NO_TIME : undefined} onChange={(v) => auth({ timestamp_header: v === "header" ? "" : undefined, timestamp_path: v === "body" ? "" : undefined })} />
      {time === "header" && <TextField label="Timestamp header" required max={200} example="X-Timestamp" missing="Enter the name of the timestamp header." code check={wrongHeader} value={a.timestamp_header ?? ""} onChange={(v) => auth({ timestamp_header: v })} />}
      {time === "body" && <PathField label="Timestamp field" required missing="Choose the timestamp field." value={a.timestamp_path} onChange={(v) => auth({ timestamp_path: v ?? "" })} />}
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
      <p className="text-xs wrap-anywhere text-muted-foreground">{saySignature(a)}{!a.signature_header && " Paste an example request below to detect the settings."}</p>
      <FormFold label="Signature settings">
        <HeaderFields />
        {!stripe && <SignedField />}
        {!inHeader(a) && <TimeFields />}
        {(inHeader(a) || timeOf(a) !== "none") && (
          <DurationField
            label="Reject requests older than" required min={1} max={WEEK} units={["s", "m", "h"]} example="5 minutes" help="Prevents old requests from being sent again (replay attacks)."
            value={a.tolerance_seconds === null ? null : a.tolerance_seconds || USUAL.tolerance_seconds} onChange={(v) => auth({ tolerance_seconds: v })}
          />
        )}
      </FormFold>
    </div>
  );
}
