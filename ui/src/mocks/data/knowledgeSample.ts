import type { HowLinked, WebEdge, WebNode } from "@/api/portal/hooks/knowledgeWeb";

// A network as large as one of a real installation, of an invented retailer.
// It is made from a fixed number, so it is the same each time.

const TOPICS: [name: string, schema: string, size: number, subjects: string[]][] = [
  ["Daily sales", "sales", 5.2, ["receipts", "store sales", "basket size", "sales targets", "hourly sales", "discounts"]],
  ["Finance", "finance", 3, ["revenue", "month close", "budgets", "store costs", "forecast", "cash flow"]],
  ["Online shop", "web", 3.4, ["web orders", "checkout", "search terms", "abandoned carts", "page views", "web returns"]],
  ["Inventory", "stock", 2.6, ["stock levels", "stock counts", "shrinkage", "reorder points", "stock age", "transfers"]],
  ["Marketing", "marketing", 2.3, ["campaigns", "email sends", "ad spend", "coupons", "audiences", "brand survey"]],
  ["Suppliers", "supply", 2.1, ["purchase orders", "lead times", "supplier scores", "contracts", "invoices", "fill rate"]],
  ["Product catalog", "product", 1.9, ["products", "categories", "product photos", "sizes", "new lines", "barcodes"]],
  ["Pricing", "pricing", 1.7, ["price changes", "competitor prices", "margins", "markdowns", "price zones", "promotions"]],
  ["Loyalty program", "loyalty", 1.5, ["members", "points", "rewards", "member visits", "member churn", "sign-ups"]],
  ["Demand forecast", "forecast", 1.3, ["weekly forecast", "holiday demand", "weather effect", "forecast error", "event calendar"]],
  ["Store operations", "stores", 1.1, ["opening hours", "store visits", "checklists", "refits", "energy use", "footfall"]],
  ["Deliveries", "delivery", 0.9, ["routes", "delivery times", "drivers", "failed deliveries", "depots"]],
  ["Customer support", "support", 0.8, ["tickets", "response times", "complaints", "call volume", "refunds"]],
  ["Staff planning", "staff", 0.7, ["shifts", "absence", "training", "hiring", "overtime"]],
];

type Kind = "knowledge_page" | "glossary_term" | "dataset" | "resource" | "script" | "prompt" | "asset" | "collection";

const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
const under = (s: string) => s.replace(/[ -]/g, "_");
const NAMES: Record<Kind, (subject: string, schema: string, topic: string) => string[]> = {
  knowledge_page: (x) => [`How we count ${x}`, `Known problems with ${x}`, `Questions about ${x}`, `${cap(x)}: who to ask`, `What changed in ${x}`, `${cap(x)} explained`],
  glossary_term: (x) => [cap(x), `Net ${x}`, `Average ${x}`],
  dataset: (x, s) => [`${s}.${under(x)}`, `${s}.${under(x)}_daily`, `${s}.${under(x)}_history`, `staging.${under(x)}`],
  resource: (x) => [`${under(x)}.csv`, `${under(x)}-notes.pdf`, `${under(x)}-2026.xlsx`],
  script: (x) => [`Refresh ${x}`, `Check ${x} every night`, `Weekly ${x} report`],
  prompt: (x) => [`Summarize ${x}`, `Explain a drop in ${x}`],
  asset: (x) => [`${cap(x)} dashboard`, `${cap(x)} by region`, `${cap(x)}, last 12 weeks`, `Monthly ${x} review`, `${cap(x)} map`],
  collection: (_, __, topic) => [`${topic} for managers`, `${topic}: board pack`],
};
const SHARES: [Kind, number][] = [["knowledge_page", 0.36], ["dataset", 0.22], ["asset", 0.17], ["script", 0.09], ["resource", 0.06], ["glossary_term", 0.05], ["prompt", 0.03], ["collection", 0.02]];
const PLACES = ["north", "south", "east", "west", "outlets", "city", "web", "weekly", "monthly", "old"];

/** Always the same numbers from 0 to 1 for the same start (mulberry32). */
function numbers(start: number): () => number {
  let a = start;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

interface Drawn { node: WebNode; kind: Kind; topic: number; links: number }

const refOf = (kind: Kind, name: string, n: number) => (kind === "dataset" ? `mcp:dataset:(trino,acme-warehouse,iceberg.${name})` : `mcp:${kind}:sample-${n}`);

class Sample {
  readonly items: Drawn[] = [];
  readonly edges: WebEdge[] = [];
  private readonly names = new Set<string>();
  private readonly had = new Set<string>();
  readonly random: () => number;

  constructor(start: number) {
    this.random = numbers(start);
  }

  pick<T>(list: readonly T[]): T {
    return list[Math.floor(this.random() * list.length)]!;
  }

  add(kind: Kind, topic: number, name = this.name(kind, topic)) {
    if (this.names.has(name)) return;
    this.names.add(name);
    this.items.push({ node: { ref: refOf(kind, name, this.items.length), kind, name }, kind, topic, links: 0 });
  }

  private name(kind: Kind, topic: number): string {
    const [title, schema, , subjects] = TOPICS[topic]!;
    const name = this.pick(NAMES[kind](this.pick(subjects), schema, title));
    if (!this.names.has(name)) return name;
    const more = `${this.pick(PLACES)}${kind === "dataset" ? "_" : " "}${this.pick(PLACES)}`;
    return kind === "dataset" ? `${name}_${more}` : `${name} (${more})`;
  }

  /** One of the first of these, more often than one of the last: some items have many links, and a start page the most. */
  hub(topic: number, kind: Kind): Drawn | undefined {
    const list = this.items.filter((i) => i.topic === topic && i.kind === kind);
    return list[Math.floor(this.random() ** (kind === "knowledge_page" ? 7 : 3.1) * list.length)];
  }

  link(from: Drawn | undefined, to: Drawn | undefined, how: HowLinked) {
    if (!from || !to || from === to) return;
    const [a, b] = [from.node.ref, to.node.ref];
    if (this.had.has(`${a} ${b}`) || this.had.has(`${b} ${a}`)) return;
    this.had.add(`${a} ${b}`);
    this.edges.push({ from: a, to: b, how: [how] });
    from.links += 1;
    to.links += 1;
  }

  /** One more link of an item, mostly within its topic. */
  grow(item: Drawn) {
    const near = this.random() < 0.2 ? (item.topic + this.pick([1, 3, 6])) % TOPICS.length : item.topic;
    const to = (kind: Kind) => this.hub(near, kind);
    const page = () => to(this.pick(["knowledge_page", "knowledge_page", "knowledge_page", "dataset", "asset", "glossary_term"]));
    const ways: Record<Kind, () => void> = {
      knowledge_page: () => this.link(item, page(), "text"),
      glossary_term: () => this.link(to("knowledge_page"), item, "text"),
      dataset: () => this.link(item, to(this.random() < 0.75 ? "dataset" : "resource"), "made_from"),
      resource: () => this.link(to("dataset"), item, "made_from"),
      script: () => (this.random() < 0.5 ? this.link(item, to("dataset"), "reads") : this.link(item, to("asset"), "makes")),
      prompt: () => this.link(item, to("dataset"), "uses"),
      asset: () => this.link(item, to("dataset"), "made_from"),
      collection: () => this.link(item, to("asset"), "contains"),
    };
    ways[item.kind]();
  }
}

const kindAt = (u: number): Kind => {
  let left = u;
  return SHARES.find(([, share]) => (left -= share) < 0)?.[0] ?? "knowledge_page";
};

/** About so many items, and so many links between them. */
export function sampleNetwork(items: number, links: number): { nodes: WebNode[]; edges: WebEdge[] } {
  const sample = new Sample(11);
  const all = TOPICS.reduce((sum, [, , size]) => sum + size, 0);
  TOPICS.forEach(([title, , size], topic) => {
    sample.add("knowledge_page", topic, `${title}: start here`);
    const until = sample.items.length + Math.round((size / all) * items) - 1;
    for (let tries = 0; sample.items.length < until && tries < items * 4; tries++) sample.add(kindAt(sample.random()), topic);
  });
  for (const item of sample.items) for (let n = 0; n < 12 && item.links === 0; n++) sample.grow(item);
  for (let n = 0; sample.edges.length < links && n < links * 20; n++) sample.grow(sample.pick(sample.items));
  const tables = sample.items.filter((i) => i.kind === "dataset" && i.links > 0 && i.links < 5);
  [3, 21, 40].forEach((n) => { if (tables[n]) tables[n].node.state = "deleted"; });
  for (let n = 0; n < 30; n++) sample.add("knowledge_page", n % TOPICS.length);
  // As the server does, only pages are listed without a link.
  return { nodes: sample.items.filter((i) => i.links > 0 || i.kind === "knowledge_page").map((i) => i.node), edges: sample.edges };
}
