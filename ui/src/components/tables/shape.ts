// What the first lines of a file say about the table it could be.

export const COLUMN_TYPES = [
  { value: "VARCHAR", label: "Text" },
  { value: "BIGINT", label: "Whole number" },
  { value: "DOUBLE", label: "Number" },
  { value: "BOOLEAN", label: "Yes/No" },
  { value: "DATE", label: "Date" },
  { value: "TIMESTAMP", label: "Date and time" },
];

const LOOKS: [string, RegExp][] = [
  ["BIGINT", /^-?(0|[1-9]\d{0,17})$/],
  ["DOUBLE", /^-?(0|[1-9]\d*)(\.\d+)?$/],
  ["BOOLEAN", /^(true|false)$/i],
  ["DATE", /^\d{4}-\d{2}-\d{2}$/],
  ["TIMESTAMP", /^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2}(\.\d+)?)?$/],
];

/** The type that every value here can be read as. A number with leading zeros is a code, so it stays text. */
export function typeOf(values: string[]): string {
  const said = values.filter((v) => v !== "");
  if (said.length === 0) return "VARCHAR";
  return LOOKS.find(([, look]) => said.every((v) => look.test(v)))?.[0] ?? "VARCHAR";
}

const MAX_NAME = 96;

/** A name for the table that the file's own name suggests. */
export const suggestedName = (file: string): string => {
  const plain = file.replace(/(\.[a-z0-9]{1,8}){1,2}$/i, "").toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "");
  return (/^\d/.test(plain) ? `t_${plain}` : plain).slice(0, MAX_NAME) || "table_1";
};

/** What is wrong with the name of a table, or "". */
export function wrongName(name: string): string {
  const given = name.trim();
  if (/^[a-z][a-z0-9_]*$/.test(given)) return "";
  if (/^\d[a-z0-9_]*$/.test(given)) return `Start with a letter, for example “t_${given}”.`;
  return "Start with a letter. Use only lowercase letters, digits and _.";
}

export interface NamedColumn {
  name: string;
  type: string;
}

/** The columns as the file has them: its first line, or a number each. */
export function columnsOf(records: string[][], header: boolean): NamedColumn[] {
  const [first = []] = records;
  const values = header ? records.slice(1) : records;
  return first.map((name, i) => ({ name: header ? name.trim().replace(/[\s,]+/g, "_") || `col${i + 1}` : `col${i + 1}`, type: typeOf(values.map((r) => (r[i] ?? "").trim())) }));
}

/** What is wrong with the name of one of the columns, or "". */
export function wrongColumn(columns: NamedColumn[], at: number): string {
  const name = columns[at]!.name.trim();
  if (/[\s,]/.test(name)) return "The name cannot contain spaces or commas.";
  const twin = columns.findIndex((c, i) => i !== at && c.name.trim().toLowerCase() === name.toLowerCase());
  return name !== "" && twin >= 0 ? `Column ${twin + 1} has the same name. Choose another name.` : "";
}
