import { describe, it, expect, vi } from "vitest";
import { declaredSize, failureMessage, fetchWithProgress, percent, progressDetail, progressTitle, savedDetail, secondsToWait, type DownloadProgress } from "./download";

// #2614: a download reports how far it has got, and a failure says why.

/** An answer whose body arrives in the pieces given. */
function streamed(pieces: string[], headers: Record<string, string> = {}, status = 200): Response {
  const enc = new TextEncoder();
  const body = new ReadableStream<Uint8Array>({
    start(c) {
      for (const p of pieces) c.enqueue(enc.encode(p));
      c.close();
    },
  });
  return new Response(body, { status, headers });
}

describe("declaredSize", () => {
  it("is the Content-Length of an uncompressed body", () => {
    expect(declaredSize(new Response("x", { headers: { "Content-Length": "31037849" } }))).toBe(31037849);
  });

  it("is not known for a compressed body, read at another size, or with no length", () => {
    expect(declaredSize(new Response("x", { headers: { "Content-Length": "10", "Content-Encoding": "gzip" } }))).toBeNull();
    expect(declaredSize(new Response(null))).toBeNull();
    expect(declaredSize(new Response("x", { headers: { "Content-Length": "nope" } }))).toBeNull();
  });
});

describe("what a running download says", () => {
  const known: DownloadProgress = { phase: "downloading", received: 13_002_342, total: 31_037_849 };
  const unknown: DownloadProgress = { phase: "downloading", received: 13_002_342, total: null };

  it("says what takes the time while the offline copy is made", () => {
    expect(progressTitle({ phase: "preparing" })).toBe("Preparing the file…");
    expect(progressDetail({ phase: "preparing" }, "offline")).toContain("Adding images and other content to the file. This usually takes less than a minute.");
    expect(progressDetail({ phase: "preparing" })).toBe("You can continue reading.");
    expect(percent({ phase: "preparing" })).toBeNull();
  });

  it("gives the share read and the bytes when the size is known", () => {
    expect(progressTitle(known)).toBe("Downloading, 41%");
    expect(progressDetail(known)).toBe("12.4 MB of 29.6 MB");
    expect(percent({ phase: "downloading", received: 50, total: 40 })).toBe(100);
  });

  it("counts the bytes when the size is not known, and makes up no share", () => {
    expect(progressTitle(unknown)).toBe("Downloading…");
    expect(progressDetail(unknown)).toBe("12.4 MB so far.");
  });

  it("says why it failed and what to do, without a status number", () => {
    expect(failureMessage(500)).toBe("Something went wrong. Try again in a minute. If the problem continues, contact an administrator.");
    expect(failureMessage(null)).toBe("The connection was lost. Check your connection and try again.");
    expect(failureMessage(403)).toContain("Downloads are turned off for your account. Contact an administrator.");
  });

  it("says what each kind of file needs once it is saved", () => {
    expect(savedDetail(4_404_019, "offline")).toBe("4.2 MB. Opens in any browser without an internet connection.");
    expect(savedDetail(100, "original")).toContain("This is the original file. Its images and data may require an internet connection.");
    expect(savedDetail(0, "file")).toBe("The file is empty.");
  });

  it("reads how long to wait after too many downloads", () => {
    const refused = (status: number, headers = {}) => ({ ok: false as const, status, res: new Response(null, { status, headers }) });
    expect(secondsToWait(refused(429, { "Retry-After": "12" }))).toBe(12);
    expect(secondsToWait(refused(429))).toBe(30);
    expect(secondsToWait(refused(500))).toBeNull();
  });
});

describe("fetchWithProgress", () => {
  it("reports preparing, then the bytes read, and returns the whole body", async () => {
    const seen: DownloadProgress[] = [];
    const got = await fetchWithProgress(async () => streamed(["abc", "defg"], { "Content-Length": "7", "Content-Type": "text/plain" }), (p) => seen.push(p), true);
    expect(got.ok).toBe(true);
    if (!got.ok) return;
    expect(await got.blob.text()).toBe("abcdefg");
    expect(got.blob.type).toBe("text/plain");
    expect(seen[0]).toEqual({ phase: "preparing" });
    expect(seen[1]).toEqual({ phase: "downloading", received: 0, total: 7 });
    expect(seen[seen.length - 1]).toEqual({ phase: "downloading", received: 7, total: 7 });
  });

  it("starts at downloading when there is nothing to prepare", async () => {
    const seen: DownloadProgress[] = [];
    await fetchWithProgress(async () => streamed(["a"]), (p) => seen.push(p));
    expect(seen[0]).toEqual({ phase: "downloading", received: 0, total: null });
  });

  it("returns a refusal unread, with its status", async () => {
    const got = await fetchWithProgress(async () => new Response(JSON.stringify({ reasons: ["x"] }), { status: 409 }), () => {});
    expect(got.ok).toBe(false);
    if (got.ok) return;
    expect(got.status).toBe(409);
    expect(await got.res?.json()).toEqual({ reasons: ["x"] });
  });

  it("says the platform was not reached when the request or the body fails", async () => {
    expect(await fetchWithProgress(() => Promise.reject(new Error("offline")), () => {})).toEqual({ ok: false, status: null });
    const broken = new Response(
      new ReadableStream({
        pull(c) {
          c.error(new Error("reset"));
        },
      }),
    );
    expect(await fetchWithProgress(async () => broken, () => {})).toEqual({ ok: false, status: null });
  });

  it("ends when its report throws, and lets go of the connection", async () => {
    const cancel = vi.fn();
    const body = new ReadableStream<Uint8Array>({ pull: (c) => c.enqueue(new Uint8Array(8)), cancel });
    let told = 0;
    const got = await fetchWithProgress(async () => new Response(body, { headers: { "Content-Length": "800" } }), () => {
      if (++told > 3) throw new Error("stopped");
    });
    expect(got).toEqual({ ok: false, status: null });
    expect(cancel).toHaveBeenCalledOnce();
  });
});
