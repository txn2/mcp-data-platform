/**
 * CodeMirror language modes, in one place.
 *
 * Both the read-only code viewer and the editable source editor need the same
 * mapping from a family to a language extension, and both are lazily loaded
 * chunks, so keeping the table here means the modes are bundled once rather
 * than duplicated across the two entry points.
 */

import type { Extension } from "@codemirror/state";
import { json } from "@codemirror/lang-json";
import { yaml } from "@codemirror/lang-yaml";
import { sql } from "@codemirror/lang-sql";
import { python } from "@codemirror/lang-python";
import { xml } from "@codemirror/lang-xml";
import { html } from "@codemirror/lang-html";
import { markdown } from "@codemirror/lang-markdown";
import { javascript } from "@codemirror/lang-javascript";
import type { CodeLanguage } from "@/components/renderers/registry";

/** The language extension for a mode, or an empty set when there is none. */
export function codeMirrorExtensions(language: CodeLanguage | undefined): Extension[] {
  switch (language) {
    case "json":
      return [json()];
    case "yaml":
      return [yaml()];
    case "sql":
      return [sql()];
    case "python":
      return [python()];
    case "xml":
      return [xml()];
    case "html":
      return [html()];
    case "markdown":
      return [markdown()];
    case "javascript":
      return [javascript({ jsx: true })];
    default:
      return [];
  }
}
