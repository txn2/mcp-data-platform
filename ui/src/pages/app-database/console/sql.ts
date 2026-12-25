import { listed } from "../words";

// Reads SQL far enough to say what a run would change (#3469). The server
// decides what runs: this is only for the question before it.

/** A text, a name, a body between dollar signs or a remark may hold a semicolon or a word like WHERE. */
const PIECE = /'(?:[^']|'')*'|"(?:[^"]|"")*"|(\$(?:[a-z_]\w*)?\$)[\s\S]*?\1|--[^\n]*|\/\*[\s\S]*?\*\/|;|[^'"$;/-]+|[\s\S]/gi;
const REMARK = /^(--|\/\*)/;

const pieces = (text: string): string[] => text.match(PIECE) ?? [];

/** The queries of a text, without the ones that are only a remark. */
export function splitSql(text: string): string[] {
  const found: string[] = [];
  let query = "";
  let real = false;
  const end = () => {
    if (real) found.push(query.trim());
    query = "";
    real = false;
  };
  for (const piece of pieces(text)) {
    if (piece === ";") end();
    else {
      query += piece;
      real ||= !REMARK.test(piece) && piece.trim() !== "";
    }
  }
  end();
  return found;
}

function bared(piece: string): string {
  if (REMARK.test(piece)) return " ";
  if (piece.length > 1 && piece.startsWith("'")) return "''";
  return /^\$\w*\$/.test(piece) ? "$$" : piece;
}

/** A query without its remarks, and with its texts emptied. */
const bare = (query: string): string => pieces(query).map(bared).join("").replace(/\s+/g, " ").trim();

/** A query without what stands in parentheses. */
function flat(text: string): string {
  let before = "";
  let now = text;
  while (now !== before) {
    before = now;
    now = now.replace(/\([^()]*\)/g, " ");
  }
  return now;
}

const verbOf = (text: string): string => (/^\(*\s*(\w+)/.exec(text)?.[1] ?? "").toUpperCase();

const READS = /^(SELECT|WITH|SHOW|EXPLAIN|VALUES|TABLE)$/;
const WRITES = "\\b(insert\\s+into|delete\\s+from|merge\\s+into|update\\s+(only\\s+)?[\\w.\"]+(\\s+(as\\s+)?\\w+)?\\s+set)\\b";
const INSIDE = new RegExp(WRITES, "i");
const ANALYZED = /^explain\b[^;]*\banalyze\b/i;

/** Whether a query changes data or the structure, as far as its words say. A function it calls can do so too. */
export function changesData(query: string): boolean {
  const text = bare(query);
  const verb = verbOf(text);
  if (!READS.test(verb)) return true;
  if (/^select\b.*\binto\s+\w/i.test(flat(text))) return true;
  if (verb === "EXPLAIN") return ANALYZED.test(text) && INSIDE.test(text);
  return verb === "WITH" && INSIDE.test(text);
}

const NAME = '((?:"[^"]+"|\\w+)(?:\\.(?:"[^"]+"|\\w+))?)';
const nameOf = (text: string): string => text.replace(/"/g, "").replace(/^public\./i, "");

/** The tables of "truncate a, b cascade" and "drop table if exists a". */
function tablesOf(text: string): string[] {
  const list = /^(?:truncate(?:\s+table)?|drop\s+table(?:\s+if\s+exists)?)\s+(.+?)(?:\s+(?:cascade|restrict|restart\s+identity|continue\s+identity)\b.*)?$/i.exec(text)?.[1] ?? "";
  return list.split(",").map((name) => nameOf(name.trim().replace(/^only\s+/i, "").replace(/[*\s]/g, ""))).filter(Boolean);
}

/** A whole row of losses at once, by the words of the query. */
function structural(text: string): string {
  if (/^truncate\b/i.test(text)) return `Every row of ${listed(tablesOf(text))} is deleted.`;
  if (/^drop\s+table\b/i.test(text)) {
    const tables = tablesOf(text);
    return tables.length === 1 ? `The table ${tables[0]} is deleted with all its rows.` : `The tables ${listed(tables)} are deleted with all their rows.`;
  }
  const schema = new RegExp(`^drop\\s+schema\\s+(?:if\\s+exists\\s+)?${NAME}`, "i").exec(text)?.[1];
  if (schema) return `All tables in ${nameOf(schema)} are deleted.`;
  const column = new RegExp(`^alter\\s+table\\b.*\\bdrop\\s+column\\s+(?:if\\s+exists\\s+)?${NAME}`, "i").exec(text)?.[1];
  return column ? `The column ${nameOf(column)} is deleted with its values.` : "";
}

const DELETES = new RegExp(`\\bdelete\\s+from\\s+(?:only\\s+)?${NAME}`, "i");
const UPDATES = new RegExp(`\\bupdate\\s+(?:only\\s+)?${NAME}(?:\\s+(?:as\\s+)?\\w+)?\\s+set\\b`, "i");

function withoutWhere(text: string): string {
  if (/\bwhere\b/i.test(text)) return "";
  const deleted = DELETES.exec(text)?.[1];
  if (deleted) return `No WHERE: every row of ${nameOf(deleted)} is deleted.`;
  const updated = UPDATES.exec(text)?.[1];
  return updated ? `No WHERE: every row of ${nameOf(updated)} is changed.` : "";
}

/** What a query takes away at once, or "". A part in parentheses is looked at too. */
export function sayLoss(query: string): string {
  const text = bare(query);
  const inside = [...text.matchAll(/\(([^()]*)\)/g)].map((m) => m[1]!);
  return structural(flat(text).trim()) || [flat(text), ...inside].map(withoutWhere).find(Boolean) || "";
}

/** A query the portal does not run, and what to do instead. */
export function notHere(query: string): string {
  const verb = verbOf(bare(query));
  if (/^(BEGIN|START|COMMIT|ROLLBACK|END|SAVEPOINT)$/.test(verb)) return "The portal starts and ends the transaction itself. Leave out BEGIN and COMMIT.";
  return verb === "COPY" ? "COPY cannot be used here. Use INSERT to add rows, or an automation to load a file." : "";
}

const MOST_QUERIES = 50;
const MOST_BYTES = 1_048_576;

/** What is wrong with the text before it is sent, or "". */
export function sqlProblem(text: string): string {
  if (new Blob([text]).size > MOST_BYTES) return "This is more than 1 MB. Run it in parts, or use an automation.";
  const queries = splitSql(text);
  if (text.trim() && queries.length === 0) return "Write a query.";
  if (queries.length > MOST_QUERIES) return `These are ${queries.length} queries. At most ${MOST_QUERIES} can run together.`;
  return queries.map(notHere).find(Boolean) ?? "";
}

/** Puts a name where the cursor stood, with a space where words would run together. */
export function putIn(text: string, name: string, at = text.length): string {
  const [before, after] = [text.slice(0, at), text.slice(at)];
  return `${before}${before && !/[\s(.,]$/.test(before) ? " " : ""}${name}${/^[\w"]/.test(after) ? " " : ""}${after}`;
}

/** A value as it is shown. */
export const sayValue = (value: unknown): string => (value !== null && typeof value === "object" ? JSON.stringify(value) : String(value));
