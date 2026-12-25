// The files of a made-up website, and what one release of it changes.

export interface MockFile {
  text?: string;
  type: string;
  size: number;
  sha: string;
}

const HTML = "text/html; charset=utf-8";
const shaOf = (text: string) => {
  let h = 7;
  for (let i = 0; i < text.length; i++) h = (h * 31 + text.charCodeAt(i)) >>> 0;
  return h.toString(16).padStart(8, "0").repeat(8);
};

const TYPES: Record<string, string> = { html: HTML, css: "text/css; charset=utf-8", js: "text/javascript; charset=utf-8", ts: "text/typescript; charset=utf-8", json: "application/json", svg: "image/svg+xml", png: "image/png", jpg: "image/jpeg", txt: "text/plain; charset=utf-8", pdf: "application/pdf", woff2: "font/woff2", xml: "application/xml", md: "text/markdown; charset=utf-8" };
export const typeOf = (path: string) => TYPES[path.split(".").pop() ?? ""] ?? (path.endsWith("_redirects") ? TYPES.txt! : "application/octet-stream");

export const textFile = (path: string, text: string): MockFile => ({ text, type: typeOf(path), size: new Blob([text]).size, sha: shaOf(path + text) });
export const dataFile = (path: string, size: number, mark = ""): MockFile => ({ type: typeOf(path), size, sha: shaOf(`${path}|${size}|${mark}`) });

const page = (title: string, body: string) => `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>${title}</title>
  <link rel="stylesheet" href="/css/site.css">
</head>
<body>
  <header><a href="/">Home</a> <a href="/opening-hours">Opening hours</a> <a href="/stores/">Stores</a> <a href="/contact">Contact</a></header>
  <main>
    <h1>${title}</h1>
    ${body}
  </main>
</body>
</html>
`;

const DRAWING = (hue: string) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 160 90"><rect width="160" height="90" fill="#eef2f6"/><rect x="12" y="10" width="60" height="7" rx="2" fill="${hue}"/><rect x="12" y="26" width="136" height="28" rx="3" fill="${hue}" opacity=".45"/><rect x="12" y="62" width="40" height="20" rx="3" fill="${hue}" opacity=".7"/><rect x="60" y="62" width="40" height="20" rx="3" fill="${hue}" opacity=".7"/><rect x="108" y="62" width="40" height="20" rx="3" fill="${hue}" opacity=".7"/></svg>`;
export const drawing = (n: number) => DRAWING(["#2f6f8f", "#5b6abf", "#3d7d5c", "#8a5a8f"][n % 4]!);

const hours = (n: number) => page("Opening hours", `<p>Monday to Friday: 9:00 to ${18 + (n % 4)}:00</p>\n    <p>Saturday: 10:00 to ${15 + (n % 3)}:00</p>\n    <p>Sunday: closed</p>`);
const start = (n: number) => page("Find a store near you", `<p class="lead">${n % 2 ? "More than 40 stores, open six days a week." : "Type a postal code to see the nearest store."}</p>\n    <img src="/img/hero.png" alt="A store at noon">\n    <p>Version ${n} of the start page.</p>`);

/** All files of the first release, or only the ones release `n` changes. */
export function filesOf(site: string, n: number, changed = false): Record<string, MockFile> {
  const t = (path: string, text: string): [string, MockFile] => [path, textFile(path, text)];
  const often = [t("index.html", start(n))];
  if (changed) {
    const other = [t("opening-hours.html", hours(n)), t("css/site.css", css(n)), t("contact.html", contact(n)), t(`news/2024-${String((n % 12) + 1).padStart(2, "0")}.html`, page(`News ${n}`, "<p>What is new in our stores.</p>")), ["img/hero.png", dataFile("img/hero.png", 240_000 + n * 910, String(n))] as [string, MockFile]];
    return Object.fromEntries([...often, other[n % other.length]!, ...(n % 3 === 0 ? [other[(n + 2) % other.length]!] : [])]);
  }
  const gallery = site === "marketing" ? 64 : 3;
  return Object.fromEntries([
    ...often,
    t("opening-hours.html", hours(1)), t("contact.html", contact(1)), t("css/site.css", css(1)),
    t("about.html", page("About us", "<p>We started with one store.</p>")),
    t("jobs.html", page("Open jobs", "<p>We look for people who like to talk.</p>")),
    t("prices.html", page("Prices", "<table><tr><td>Delivery</td><td>$5.00</td></tr></table>")),
    t("stores/index.html", page("Stores", '<ul id="stores"></ul><script src="/js/stores.js"></script>')),
    t("stores/oak-street.html", page("Oak Street", "<p>12 Oak Street. Open until 18:00.</p>")),
    t("stores/harbor.html", page("Harbor", "<p>3 Harbor Road. Open until 20:00.</p>")),
    t("stores/list.json", JSON.stringify([{ name: "Oak Street", open: "9:00" }, { name: "Harbor", open: "8:00" }], null, 2)),
    t("js/stores.ts", 'type Store = { name: string; open: string };\n\nconst stores: Store[] = await (await fetch("/stores/list.json")).json();\nconst list = document.querySelector("#stores")!;\nlist.replaceChildren(...stores.map((s) => Object.assign(document.createElement("li"), { textContent: `${s.name}, from ${s.open}` })));\n'),
    t("js/stores.js", 'const s=await(await fetch("/stores/list.json")).json();document.querySelector("#stores").replaceChildren(...s.map(e=>Object.assign(document.createElement("li"),{textContent:`${e.name}, from ${e.open}`})));\n'),
    t("_redirects", "/hours /opening-hours 301\n/shops/* /stores/:splat 301\n/team /about 302\n"),
    t("_layouts/page.html", `<!doctype html>\n<html lang="en">\n<head>\n  <title>{{ page.title }}</title>\n</head>\n<body>\n  {% include menu.html %}\n  <main>{{ content }}</main>\n  <p>Prices include tax.</p>\n</body>\n</html>\n`), t("_includes/menu.html", '<a href="/">Home</a> <a href="/stores/">Stores</a>\n'),
    t("img/map.svg", drawing(1)),
    ["img/hero.png", dataFile("img/hero.png", 240_000)], ["fonts/text.woff2", dataFile("fonts/text.woff2", 48_200)], ["downloads/price-list.pdf", dataFile("downloads/price-list.pdf", 1_400_000)],
    ...Array.from({ length: gallery }, (_, i): [string, MockFile] => { const path = `img/gallery/store-${String(i + 1).padStart(2, "0")}.jpg`; return [path, dataFile(path, 82_000 + i * 1_370)]; }),
  ]);
}

function css(n: number) {
  return `:root { --main: ${n % 2 ? "#1b5e7a" : "#23404f"}; }\nbody { margin: 0; font: 16px/1.5 system-ui; color: #1a1a1a; }\nheader { display: flex; gap: 1rem; padding: 1rem; background: var(--main); }\nmain { max-width: ${60 + (n % 5)}rem; margin: auto; padding: 1rem; }\n`;
}

function contact(n: number) {
  return page("Contact", `<p>Call us: (555) 010-${String(1000 + (n % 9) * 111).slice(0, 4)}</p>\n    <form action="/contact"><label>Your question <textarea name="question"></textarea></label></form>`);
}

export const isPage = (path: string) => path.endsWith(".html") && !path.startsWith("_");
/** "/opening-hours" for opening-hours.html, "/stores/" for stores/index.html. */
export const addressOfPage = (path: string) => `/${path.replace(/(^|\/)index\.html$/, "$1").replace(/\.html$/, "")}`;
export const titleOf = (f?: MockFile) => f?.text?.match(/<title>(.*?)<\/title>/)?.[1];

export interface FileChange {
  path: string;
  change: "added" | "changed" | "deleted";
  content_type: string;
  size?: number;
  size_before?: number;
}

export function changesOf(before: Record<string, MockFile>, after: Record<string, MockFile>): FileChange[] {
  const paths = [...new Set([...Object.keys(before), ...Object.keys(after)])].sort();
  return paths.flatMap((path): FileChange[] => {
    const [a, b] = [before[path], after[path]];
    if (a && b) return a.sha === b.sha ? [] : [{ path, change: "changed", content_type: b.type, size: b.size, size_before: a.size }];
    return [b ? { path, change: "added", content_type: b.type, size: b.size } : { path, change: "deleted", content_type: a!.type, size_before: a!.size }];
  });
}

const redirectLines = (files: Record<string, MockFile>) => (files["_redirects"]?.text ?? "").split("\n").map((l) => l.trim().split(/\s+/)).filter((p) => p.length >= 2);
export const redirectsOf = (files: Record<string, MockFile>) => redirectLines(files).map(([from, to, status]) => ({ from: from!, to: to!, status: Number(status ?? 301) }));
export const withRedirects = (files: Record<string, MockFile>, more: { from: string; to: string }[]) => {
  const all = new Map([...redirectsOf(files), ...more.map((r) => ({ ...r, status: 301 }))].map((r) => [r.from, r]));
  return { ...files, _redirects: textFile("_redirects", [...all.values()].map((r) => `${r.from} ${r.to} ${r.status}`).join("\n") + "\n") };
};
