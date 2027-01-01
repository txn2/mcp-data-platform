import type { IndexPolicy } from "@/api/resources/types";
/**
 * Sending one file of a bulk upload to POST /api/v1/resources (#1862).
 *
 * XMLHttpRequest rather than fetch because fetch reports no upload progress,
 * and a batch of large images with no progress reads as a hung page. The auth
 * and CSRF headers are the ones every resource request carries
 * (api/resources/client.ts).
 */

import { applyCsrfHeader } from "@/api/csrf";
import { BASE_URL } from "@/api/resources/client";
import { renewSession } from "@/lib/desktopApp";
import { useAuthStore } from "@/stores/auth";

/**
 * What the server did with a file it accepted: stored it new, recorded it as the
 * next version of the file already at that address, or found the same bytes
 * already there and wrote nothing.
 */
export type UploadOutcome = "created" | "revised" | "unchanged";

/** The answer to one upload. */
export interface SendResult {
  ok: boolean;
  status: number;
  outcome?: UploadOutcome;
  id?: string;
  /** The server's own reason, for a refused upload. */
  error?: string;
}

/** A library of files, as the create API names it. */
interface ScopeTarget {
  scope: "user" | "persona" | "global" | "project";
  scope_id: string;
}

/** Everything one file's form carries. */
export interface SendFields {
  target: ScopeTarget;
  path: string;
  displayName: string;
  description: string;
  tags: string[];
  /** How search indexes the file; absent leaves it to the rules (#2111). */
  index?: IndexPolicy;
  filename: string;
  file: File;
  /** Declared for a file the browser handed over untyped. */
  mimeType: string;
}

/**
 * sendForm builds the multipart body. The file goes last: the server streams
 * that part to storage where it finds it and refuses a form with a part behind
 * it, so every field, if_exists included, is appended first.
 */
export function sendForm(f: SendFields): FormData {
  const fd = new FormData();
  fd.set("scope", f.target.scope);
  if (f.target.scope_id) fd.set("scope_id", f.target.scope_id);
  fd.set("path", f.path);
  fd.set("display_name", f.displayName.trim());
  fd.set("description", f.description);
  for (const t of f.tags) fd.append("tags", t);
  if (f.index) fd.set("index", f.index);
  // An address already holding the same bytes is left alone and one holding
  // different bytes gets a new version, so re-uploading a folder that is
  // mostly unchanged writes only what changed.
  fd.set("if_exists", "skip_unchanged");
  const body = f.mimeType && f.file.type === "" ? new Blob([f.file], { type: f.mimeType }) : f.file;
  fd.set("file", body, f.filename);
  return fd;
}

/** readOutcome is the outcome the server named, or undefined when it named none. */
function readOutcome(body: { outcome?: string }): UploadOutcome | undefined {
  if (body.outcome === "revised" || body.outcome === "unchanged" || body.outcome === "created") {
    return body.outcome;
  }
  return undefined;
}

/** parseBody reads a JSON body, or an empty object for one that is not JSON. */
function parseBody(text: string): Posted["body"] {
  try {
    const parsed: unknown = JSON.parse(text);
    return parsed && typeof parsed === "object" ? (parsed as Posted["body"]) : {};
  } catch {
    return {};
  }
}

/** What came back for a form that was sent. Nothing came back where the status is 0. */
export interface Posted {
  status: number;
  body: { id?: string; outcome?: string; error?: string; detail?: string };
  /** Why it did not arrive, or was refused. Undefined once it is there. */
  why?: string;
}

/** settle turns what came back into the result of an upload into Resources. */
function settle({ status, body, why }: Posted, replaces: boolean): SendResult {
  if (why !== undefined) return { ok: false, status, error: why };
  const outcome = readOutcome(body);
  // Every create names what it did. An answer that names nothing is not one
  // this client can report as stored, so it is shown as the failure it is.
  if (!outcome && !replaces) return { ok: false, status, error: "The upload result is unknown. Check whether the file was added." };
  return { ok: true, status, outcome, ...(body.id && { id: body.id }) };
}

/**
 * sendFile uploads one form and reports progress as a fraction of the bytes
 * sent. It never rejects: a refusal and a dropped connection are both results,
 * so one file's failure is recorded against that file and nothing else. In
 * Plexara Desktop an upload whose session had ended is sent again (#3720).
 */
export async function sendFile(
  form: FormData,
  onProgress: (fraction: number) => void,
  makeRequest: () => XMLHttpRequest = () => new XMLHttpRequest(),
  signal?: AbortSignal,
  /** The file that gets this as its new version. Without it: a new file. */
  replaces?: string,
): Promise<SendResult> {
  const to = replaces ? `${BASE_URL}/${encodeURIComponent(replaces)}/content` : BASE_URL;
  return settle(await postForm(to, form, onProgress, makeRequest, signal), replaces !== undefined);
}

/** The same for a form that goes to any address of the platform. */
export async function postForm(to: string, form: FormData, onProgress: (fraction: number) => void, makeRequest: () => XMLHttpRequest = () => new XMLHttpRequest(), signal?: AbortSignal): Promise<Posted> {
  const send = () => postOnce(to, form, onProgress, makeRequest, signal);
  let result = await send();
  if (result.status === 401 && (await renewSession())) result = await send();
  if (result.status === 401) useAuthStore.getState().expireSession();
  return result;
}

/** What a finished request was answered with. */
function answerOf(xhr: XMLHttpRequest): Posted {
  const body = parseBody(xhr.responseText ?? "");
  const taken = xhr.status >= 200 && xhr.status < 300;
  return { status: xhr.status, body, ...(!taken && { why: body.error || body.detail || xhr.statusText || `HTTP ${xhr.status}` }) };
}

function postOnce(to: string, form: FormData, onProgress: (fraction: number) => void, makeRequest: () => XMLHttpRequest, signal?: AbortSignal): Promise<Posted> {
  return new Promise((resolve) => {
    const xhr = makeRequest();
    xhr.open("POST", to);
    xhr.withCredentials = true;
    const headers: Record<string, string> = {};
    const { apiKey, authMethod } = useAuthStore.getState();
    if (authMethod === "apikey" && apiKey) headers["X-API-Key"] = apiKey;
    applyCsrfHeader(headers, "POST");
    for (const [name, value] of Object.entries(headers)) xhr.setRequestHeader(name, value);
    xhr.upload.onprogress = (e: ProgressEvent) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total);
    };
    const lost = (why: string) => resolve({ status: 0, body: {}, why });
    xhr.onload = () => resolve(answerOf(xhr));
    xhr.onerror = () => lost("The connection was lost during the upload.");
    xhr.onabort = () => lost("Stopped");
    signal?.addEventListener("abort", () => xhr.abort());
    if (signal?.aborted) {
      lost("Stopped");
      return;
    }
    xhr.send(form);
  });
}
