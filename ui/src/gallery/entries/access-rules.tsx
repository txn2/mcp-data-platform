import { useState } from "react";

import { RuleEditor, type RuleEditorProps } from "@/components/ui/rule";
import { RefusedAddresses } from "@/components/ui/rule-address";
import type { Rule, RuleItem, RuleKind, RuleSet } from "@/lib/rule";
import type { GalleryEntry } from "../types";

const rulesOf = (...lines: string[]): Rule[] => lines.map((l) => ({ effect: l.startsWith("deny ") ? "deny" : "allow", pattern: l.slice(l.indexOf(" ") + 1) }));
const group = (name: string, list: [id: string, detail: string][]): RuleItem[] => list.map(([id, detail]) => ({ id, detail, group: name }));
const code = (text: string) => <code>{text}</code>;

const tools: RuleItem[] = [
  ...group("Data", [
    ["trino_query", "Read rows from a table with SQL"],
    ["trino_browse", "List tables and columns"],
    ["trino_describe_table", "See the columns of one table"],
    ["trino_execute", "Change data with SQL"],
    ["trino_export", "Save a query’s rows to a file"],
    ["s3_list", "List stored files"],
    ["s3_object", "Read, write or delete a stored file"],
  ]),
  ...group("Creating and changing items", [
    ["manage_script", "Create, change or delete automations"],
    ["manage_asset", "Change or delete assets"],
    ["save_asset", "Save a new asset"],
    ["manage_project", "Create, change or archive projects"],
    ["manage_site", "Create, change or delete websites"],
  ]),
  ...group("Other", [
    ["search", "Find anything in the portal"],
    ["fetch", "Open an item by its address"],
    ["api_discover", "List the operations of an external service"],
    ["list_connections", "List the connections"],
    ["platform_info", "Read how this portal is set up"],
  ]),
];
const vendor = (n: number) => `vendor_${String(n).padStart(3, "0")}_call`;
const crowd: RuleItem[] = [...tools, ...Array.from({ length: 380 }, (_, i) => ({ id: vendor(i + 1), group: "Connected servers" }))];
const LONG = "regional_operations_and_store_support_reporting_export_for_all_districts";
const longest: RuleItem[] = [{ id: LONG, detail: "Exports the whole reporting set for every store, region and district, with returns and gift cards", group: "Data" }, ...tools];

const TOOLS: RuleKind = {
  word: ["tool", "tools"],
  yes: "Can use",
  no: "Cannot use",
  says: (n, all) => <>This persona {n ? "can use" : "cannot use"} <b>{n ? `${n} of ${all} tools` : "any tools"}</b>.</>,
  how: "A tool is closed until a rule allows it. A rule that denies always wins.",
  example: "trino_*",
  help: <>{code("trino_*")} covers every tool whose name starts with trino_, including ones added later.</>,
};
const CONNECTIONS: RuleKind = {
  word: ["connection", "connections"],
  yes: "Can reach",
  no: "Cannot reach",
  says: (n, all) => <>This persona can reach <b>{n ? `${n} of ${all} connections` : "no connections"}</b>.</>,
  how: "A connection is closed until a rule allows it. A rule that denies always wins.",
  example: "store-*",
  help: <>{code("store-*")} covers every connection whose name starts with store-, including ones added later.</>,
};
const sayTables = (n: number, all: number) => (n === all ? `all ${all} tables` : n ? `${n} of ${all} tables` : "no tables");
const TABLES: RuleKind = {
  word: ["table", "tables"],
  open: true,
  starts: true,
  yes: "Read",
  no: "Left out",
  says: (n, all) => <>The scan reads <b>{sayTables(n, all)}</b>.</>,
  how: "Every table is read unless a rule leaves it out.",
  example: "main.finance",
  help: <>Write the start of a name. {code("main.finance")} leaves out every table in finance, also later ones. {code("main.finance.budget_2026")} leaves out one table.</>,
};
const connections = [
  ...group("Databases", [["warehouse", "Trino"], ["warehouse-old", "Trino"], ["store-app", "Application database"], ["store-reviews", "Application database"]]),
  ...group("Outside services", [["maps-api", "API"], ["weather-api", "API"]]),
];
const tables: RuleItem[] = Object.entries({
  sales: ["sales_daily", "sales_weekly", "returns_daily"],
  stock: ["stock_now", "tmp_stock_load"],
  finance: ["tmp_board_pack", "budget_2026", "budget_2026_old"],
}).flatMap(([schema, names]) => names.map((t) => ({ id: `main.${schema}.${t}`, group: schema })));

const sets: RuleSet[] = [
  { name: "Everything", about: "Every tool, and every new one", rules: rulesOf("allow *") },
  { name: "Reading only", about: "Search and run queries. Cannot save, send or change data", rules: rulesOf("allow search", "allow fetch", "allow *_browse", "allow *_describe_*", "allow *_discover", "allow *_list", "allow list_*", "allow trino_query", "allow platform_info") },
  { name: "Nothing", about: "Removes every rule, so no tool is left", rules: [] },
];
const typical = rulesOf("allow search", "allow fetch", "allow trino_*", "deny trino_ex*", "allow save_asset");
const many = ["allow *", ...Array.from({ length: 40 }, (_, i) => `deny ${vendor(i * 9 + 1)}`)];

/** Saves after a moment, or never. */
function Editor({ start, fails, ...props }: Partial<RuleEditorProps> & { start: Rule[]; fails?: boolean }) {
  const [saved, setSaved] = useState(start);
  const save = async (rules: Rule[]) => {
    await new Promise((done) => setTimeout(done, 500));
    if (fails) throw new Error("the connection was lost");
    setSaved(rules);
  };
  return <RuleEditor kind={TOOLS} items={tools} saved={saved} onSave={save} sets={sets} {...props} />;
}

const SHUT = {
  note: "People outside the company use this persona, so everything is closed to it. The rules below are kept, and apply again if that is turned off.",
  why: "Closed for people outside the company",
};

export const accessRules: GalleryEntry = {
  id: "access-rules",
  title: "Access rules and patterns",
  covers: ["rule", "rule-add", "rule-address", "rule-items", "rule-lines", "rule-parts", "rule-questions", "rule-save"],
  use: "Where things are let through or kept out by name, and new ones will appear later: the tools and connections of a persona, or the tables a scan leaves out.",
  avoid: "Do not use it to choose a fixed set of things: use a picker. Do not use it for a few names without patterns: use repeating rows.",
  specimens: [
    { name: "Tools a persona can use", show: () => <Editor start={typical} /> },
    { name: "Connections a persona can reach", show: () => <Editor kind={CONNECTIONS} items={connections} sets={[]} start={rulesOf("allow warehouse", "allow store-*")} /> },
    { name: "Tables a scan leaves out", show: () => <Editor kind={TABLES} items={tables} sets={[]} start={rulesOf("deny main.finance", "deny main.stock.tmp_stock_load")} /> },
    { name: "Refused addresses", show: () => <RefusedAddresses added={["203.0.113.0/24", "2001:db8:40::/48"]} /> },
    { name: "No rules", show: () => <Editor start={[]} /> },
    { name: "One rule", show: () => <Editor start={rulesOf("allow fetch")} /> },
    { name: "Rules that do nothing, and the longest names", show: () => <Editor items={longest} start={rulesOf(`allow ${LONG}`, "allow *", "deny vendor_something_that_was_removed_last_year_*", `deny ${LONG.slice(0, 30)}*`)} /> },
    { name: "Many rules and many tools", show: () => <Editor items={crowd} start={rulesOf(...many)} /> },
    { name: "Saving fails", show: () => <Editor start={typical} fails /> },
    { name: "Read only", show: () => <Editor start={typical} still /> },
    { name: "A persona for people outside the company", show: () => <Editor start={typical} shut={SHUT} /> },
    { name: "Loading", show: () => <Editor start={[]} load="loading" /> },
    { name: "Not loaded", show: () => <Editor start={[]} load="failed" onAgain={() => {}} /> },
    { name: "Refused addresses, none added", show: () => <RefusedAddresses added={[]} still /> },
    { name: "Refused addresses, many added", show: () => <RefusedAddresses added={["2001:db8:1234:5678:9abc:def0:1234:5670/124", "192.0.2.1/32", ...Array.from({ length: 60 }, (_, i) => `198.18.${i}.0/24`)]} /> },
    { name: "Refused addresses, not loaded", show: () => <RefusedAddresses added={[]} load="failed" onAgain={() => {}} /> },
  ],
};
