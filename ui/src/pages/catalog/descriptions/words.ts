import type { ApiDescription } from "@/api/admin/hooks/catalogDocuments";
import { plural, sayNumber } from "@/lib/values";

const FORMATS: Record<ApiDescription["format"], { word: string; language: string }> = {
  openapi_yaml: { word: "OpenAPI, YAML", language: "YAML" },
  openapi_json: { word: "OpenAPI, JSON", language: "JSON" },
  graphql: { word: "GraphQL schema", language: "GraphQL" },
};

export const formatWord = (format: string) => FORMATS[format as ApiDescription["format"]]?.word ?? format;
export const languageOf = ({ format }: ApiDescription) => FORMATS[format]?.language;

export const STATES: Record<string, string> = { read: "Still read", missing: "Not found by the last scan", connection_deleted: "Connection deleted" };

export const sayChanges = ({ changes }: ApiDescription) => (changes > 0 ? sayNumber(changes) : "None");
export const saySeen = ({ changes }: ApiDescription) => (changes > 0 ? ` Scans have seen ${plural(changes, "change")}.` : "");

const ONE_LINE = 90;

/** JSON that came on one line, with line breaks, or null where it is shown as it is. */
export function withBreaks({ format }: ApiDescription, text: string): string | null {
  if (format !== "openapi_json" || text.length <= ONE_LINE || text.trim().includes("\n")) return null;
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return null;
  }
}
