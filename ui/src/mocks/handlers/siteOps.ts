import { http, HttpResponse } from "msw";
import type { Site } from "@/api/portal/hooks/sites";
import type { CaptureAccount, CaptureBody, CaptureSize } from "@/api/portal/hooks/siteContent";

// The mocks of the newer Sites routes (#2636, #2647, #2629, #2630): the name
// check, a site's traffic and each replica's, a site file's bytes, and
// removing an environment. They read the sites the Sites mock holds.

const base = "/api/v1/portal/sites";

/** What a typed name becomes, as the server makes it (#2636). */
export function nameFrom(input: string): string {
  return input
    .toLowerCase()
    .replace(/[\s_./:+\-–—]+/g, "-")
    .replace(/[^a-z0-9-]/g, "")
    .replace(/-+/g, "-")
    .replace(/^-|-$/g, "");
}

function refusalOf(name: string, taken: (n: string) => boolean): string {
  if (!name) return "Type a name with at least one letter or digit.";
  if (!/^[a-z]/.test(name)) return `Site name "${name}": start with a letter, then use letters, digits and single hyphens.`;
  if (name.length > 57) return `Site name "${name}" is ${name.length} characters: every address of a site adds "--" and an environment name to it, and one part of an address can be at most 63 characters, so a site name can be at most 57.`;
  if (name.length === 2) return `Site name "${name}": address ${name}--dev has "--" in its 3rd and 4th characters, the form DNS reserves for an encoded international domain name (RFC 5891), so certificate authorities refuse it: a site name cannot be two characters.`;
  if (taken(name)) return `A site named "${name}" exists. Choose another name.`;
  return "";
}

function totals(requests: number, p95: number) {
  return {
    requests,
    classes: { "2xx": Math.round(requests * 0.92), "3xx": Math.round(requests * 0.03), "4xx": Math.round(requests * 0.04), "5xx": requests - Math.round(requests * 0.92) - Math.round(requests * 0.03) - Math.round(requests * 0.04), other: 0 },
    cached: Math.floor(requests * 0.992),
    refused: requests > 10_000 ? 340 : 0,
    p50_ms: Math.round(p95 / 3),
    p95_ms: p95,
    p99_ms: Math.round(p95 * 2.2),
  };
}

const CAPTURED = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==";

const NO_ACCOUNT: CaptureAccount = { needed: false, confirmed: false, email: "", name: "", issuer: "", signed_in: false, address: "" };
let captureAccount = NO_ACCOUNT;

/** setCaptureAccount is the application account the caller's captures are drawn as (#3006); none needed until a test sets one. */
export function setCaptureAccount(a?: Partial<CaptureAccount>) {
  captureAccount = { ...NO_ACCOUNT, ...a };
}

const SCREEN: Record<CaptureSize, [number, number]> = { phone: [390, 844], tablet: [820, 1180], desktop: [1280, 800] };

/** capturePictures is each picture of a capture that returns several: one per size, and three of a whole page at /long. */
function capturePictures(b: CaptureBody, pageWidth: number) {
  const sizes = b.sizes ?? [b.size ?? "desktop"];
  const heights = b.full_page && b.path.startsWith("/long") ? [5000, 5000, 4000] : undefined;
  if (!b.sizes && !heights) return undefined;
  return sizes.flatMap((size) =>
    (heights ?? [SCREEN[size][1]]).map((height, i) => ({
      size, y: i * 5000, width: SCREEN[size][0], height, page_width: Math.max(pageWidth, SCREEN[size][0]), page_height: heights ? 14000 : 2160,
      wider_than_screen: pageWidth > SCREEN[size][0], image: CAPTURED,
    })),
  );
}

// captureRefusal is the server's refusal of a capture's options (#3029), in
// its words: a step whose element never appears (".never"), and a
// clip_selector that matches nothing (".none").
function captureRefusal(b: CaptureBody): string {
  const n = (b.steps ?? []).findIndex((s) => "wait_for" in s && s.wait_for === ".never");
  if (n >= 0) return `step ${n + 1} (wait_for ".never") did not appear within 10 seconds`;
  if (b.clip_selector === ".none") return `clip_selector ".none" matches no element on the page`;
  return "";
}
const PNG = Uint8Array.from(atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="), (c) => c.charCodeAt(0));

export function siteOpsHandlers(find: (name: string) => Site | undefined, names: () => string[]) {
  return [
    http.post(`${base}/check-name`, async ({ request }) => {
      const b = (await request.json()) as { name: string };
      const name = nameFrom(b.name);
      const refusal = refusalOf(name, (n) => names().includes(n));
      return HttpResponse.json({
        input: b.name,
        name,
        addresses: name ? { dev: `https://${name}--dev.pages.example.net`, prod: `https://${name}.pages.example.net` } : {},
        environment_name_room: Math.max(0, Math.min(32, 61 - name.length)),
        ...(refusal ? { refusal } : {}),
      });
    }),
    http.get(`${base}/:site/traffic`, ({ params, request }) => {
      const s = find(params.site as string);
      if (!s) return HttpResponse.json({ detail: "no such site" }, { status: 404 });
      const range = new URL(request.url).searchParams.get("range") ?? "24h";
      const steps = range === "1h" ? 60 : range === "24h" ? 96 : range === "7d" ? 168 : 120;
      const now = Date.now();
      const step = range === "1h" ? 60_000 : range === "24h" ? 900_000 : range === "7d" ? 3_600_000 : 21_600_000;
      const series = Array.from({ length: steps }, (_, i) => ({ at: new Date(now - (steps - i) * step).toISOString(), ...totals(40 + ((i * 37) % 60), 30 + ((i * 13) % 40)) }));
      const environments = Object.fromEntries(s.environments.filter((e) => e.name !== "dev").map((e, i) => [e.name, totals(1200 / (i + 1), 48 + i * 10)]));
      return HttpResponse.json({ range, step_seconds: step / 1000, recording: true, total: totals(2400, 52), series, environments });
    }),
    http.get("/api/v1/admin/sites/traffic/replicas", ({ request }) =>
      HttpResponse.json({
        range: new URL(request.url).searchParams.get("range") ?? "24h",
        recording: true,
        replicas: [
          { instance: "platform-7d9f-a:8080", ...totals(52000, 44) },
          { instance: "platform-7d9f-b:8080", ...totals(51000, 47) },
        ],
      }),
    ),
    http.get(`${base}/:site/file/content`, ({ request }) => {
      const path = new URL(request.url).searchParams.get("path") ?? "";
      if (/\.(png|webp)$/.test(path)) return new HttpResponse(PNG, { headers: { "Content-Type": "image/png" } });
      return new HttpResponse(`# ${path}\n`, { headers: { "Content-Type": "text/plain; charset=utf-8" } });
    }),
    http.post(`${base}/:site/environments/:name/capture`, async ({ params, request }) => {
      const b = (await request.json()) as CaptureBody;
      if (b.path.startsWith("/busy")) return HttpResponse.json({ detail: "You have captured 10 pages in the last minute. Try again in 40 seconds." }, { status: 422 });
      const refused = captureRefusal(b);
      if (refused) return HttpResponse.json({ detail: refused }, { status: 422 });
      if (captureAccount.needed && !captureAccount.signed_in) {
        return HttpResponse.json({ detail: `${params.name} signs people in through its application, so it is captured as your account there, and you have not confirmed one. Sign in and confirm it in a browser at ${captureAccount.address} and capture again.` }, { status: 422 });
      }
      const size = b.sizes?.[0] ?? b.size ?? "desktop";
      const phone = size === "phone";
      const missing = b.path.startsWith("/blog/lunch");
      const failed = missing ? [] : [{ url: "/media/team.jpg", status: 404 }];
      // #3029: a cropped or scaled picture reports its own pixels; .hero is 400 by 150.
      const [width, height] = b.output_width ? [b.output_width, Math.round(b.output_width * 0.375)] : b.clip_selector ? [400, 150] : SCREEN[size];
      return HttpResponse.json({
        site: params.site, environment: params.name, path: b.path, size, width, height, pictures: capturePictures(b, phone && !missing ? 612 : 0),
        page_width: phone && !missing ? 612 : SCREEN[size][0], page_height: 2160, wider_than_screen: phone && !missing, status: missing ? 404 : 200,
        not_found: missing, failed, notes: [], image: b.format && b.format !== "png" ? CAPTURED.replace("image/png", `image/${b.format}`) : CAPTURED,
      });
    }),
    http.get(`${base}/:site/environments/:name/capture-account`, () => HttpResponse.json(captureAccount)),
    http.delete(`${base}/:site/environments/:name/capture-account`, () => {
      setCaptureAccount({ needed: true, address: captureAccount.address });
      return new HttpResponse(null, { status: 204 });
    }),
    http.delete(`${base}/:site/environments/:name`, ({ params }) => {
      const s = find(params.site as string);
      if (!s) return HttpResponse.json({ detail: "no such site" }, { status: 404 });
      const name = params.name as string;
      if (name === "dev" || name === "prod") return HttpResponse.json({ detail: `every site has dev and prod, so ${name} cannot be removed: only the environments between them can be` }, { status: 422 });
      s.environments = s.environments.filter((e) => e.name !== name);
      return HttpResponse.json(s);
    }),
  ];
}
