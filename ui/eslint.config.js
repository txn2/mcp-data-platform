import js from "@eslint/js";
import globals from "globals";
import reactHooks from "eslint-plugin-react-hooks";
import sonarjs from "eslint-plugin-sonarjs";
import importX from "eslint-plugin-import-x";
import { createTypeScriptImportResolver } from "eslint-import-resolver-typescript";
import tseslint from "typescript-eslint";
import local from "./eslint-rules/index.js";

// Frontend complexity/coupling/layering gates (#816), the frontend analog of
// the Go `make verify` budgets: gocyclo <= 10 -> `complexity` <= 10, and
// gocognit <= 15 -> `sonarjs/cognitive-complexity` <= 15 (same algorithm and
// default threshold). Coupling is gated with `import-x/no-cycle` (a cycle is
// tight coupling by definition). Size proxies (`max-lines`,
// `max-lines-per-function`, `max-params`, `import-x/max-dependencies`) stay at
// `warn`: they flag regrowth for a follow-up split without blocking the build.
//
// Ratchet strategy (mirrors how the Go budgets were seeded): the error-level
// rules run against an ESLint bulk-suppressions baseline (`eslint-suppressions.json`),
// so existing violations do not fail CI while any NEW violation does. Regenerate
// the baseline only when intentionally splitting a legacy file:
//   npx eslint --suppress-rule complexity --suppress-rule sonarjs/cognitive-complexity
//   npx eslint --prune-suppressions   # drop entries a fixed file no longer needs
// See docs and the #816 triage list before adding to the baseline.
export default tseslint.config(
  // Build output and generated MSW service workers are not hand-edited source.
  // test-results and playwright-report are Playwright's own output. They hold
  // no source, and they appear and disappear while a run is in progress, so
  // globbing them fails outright (ENOENT) when lint and e2e run at the same
  // time. Both are gitignored.
  {
    ignores: [
      "dist",
      "dist-content-viewer",
      "dist-content-viewer-css",
      "public/mockServiceWorker.js",
      "test-results",
      "playwright-report",
    ],
  },
  {
    extends: [js.configs.recommended, ...tseslint.configs.recommended],
    files: ["**/*.{ts,tsx}"],
    languageOptions: {
      ecmaVersion: 2020,
      globals: globals.browser,
    },
    plugins: {
      "react-hooks": reactHooks,
      sonarjs,
      "import-x": importX,
    },
    settings: {
      // Resolve TS path aliases (`@/*` -> `src/*`, see tsconfig.json) and
      // extensionless imports so `import-x/no-cycle` can follow the real graph.
      "import-x/resolver-next": [
        createTypeScriptImportResolver({ project: "./tsconfig.json" }),
      ],
      // no-cycle traverses the graph by re-parsing each imported module to find
      // its own imports. Without mapping `.ts`/`.tsx` to the TS parser, that
      // re-parse fails silently on typed source and the return edge of a cycle
      // is never seen — the rule fails open. This mapping is what makes it real.
      "import-x/parsers": {
        "@typescript-eslint/parser": [".ts", ".tsx", ".cts", ".mts"],
      },
    },
    rules: {
      // The two rules react-hooks 5's recommended set held. From 7 the set also
      // carries the React Compiler rules (set-state-in-effect, refs, purity
      // and others), which this tree has not been brought under.
      "react-hooks/rules-of-hooks": "error",
      "react-hooks/exhaustive-deps": "warn",
      // Allow underscore-prefixed args/vars/destructure to mark intentionally unused.
      "@typescript-eslint/no-unused-vars": [
        "error",
        {
          argsIgnorePattern: "^_",
          varsIgnorePattern: "^_",
          caughtErrorsIgnorePattern: "^_",
          destructuredArrayIgnorePattern: "^_",
        },
      ],

      // --- Complexity budget (mirrors the Go per-function gates) ---
      // gocyclo <= 10 analog. Error-level: enforced on new/changed code via the
      // suppressions baseline for existing offenders.
      complexity: ["error", 10],
      // gocognit <= 15 analog (same algorithm, same default threshold).
      "sonarjs/cognitive-complexity": ["error", 15],

      // --- Coupling / layering ---
      // A cycle is tight coupling by definition; the highest-value structural
      // rule. Error-level. `maxDepth` bounds traversal cost on a large graph.
      "import-x/no-cycle": ["error", { maxDepth: 4, ignoreExternal: true }],

      // --- Size / fan-out proxies (advisory, follow-up split signal) ---
      // Per-file size backstop against component regrowth (#766). Error-level as
      // of #819, which decomposed the last oversized pages/hooks; all non-generated
      // source is now under the budget. Split a file by responsibility when it
      // trips this — see pages/settings/connections/ and pages/settings/persona/
      // for the pattern. Generated types and mock fixtures are exempt below.
      "max-lines": ["error", 600],
      // Targets a giant component function specifically (what `max-lines` blends
      // into whole-file count). Blank lines/comments are not the smell.
      "max-lines-per-function": [
        "warn",
        { max: 250, skipBlankLines: true, skipComments: true },
      ],
      // Excessive positional args are a coupling smell for helpers/hooks. React
      // components take a single props object, so this rarely fires on them.
      "max-params": ["warn", 5],
      // Import fan-out as a cohesion proxy: a module pulling in too many others
      // is usually doing too much. Advisory; type-only imports are excluded.
      "import-x/max-dependencies": [
        "warn",
        { max: 25, ignoreTypeImports: true },
      ],

      // --- Copy-paste / dead-branch growth (sonarjs) ---
      "sonarjs/no-identical-functions": "warn",
      "sonarjs/no-collapsible-if": "warn",
    },
  },
  {
    // One name order across the portal (#2389): a bare .sort() or a
    // localeCompare is refused in source; names go through
    // src/lib/sortByName.ts, other data passes an explicit comparator. The
    // mocks stand in for the server, whose order the pages do not rely on.
    files: ["src/**/*.{ts,tsx}"],
    ignores: ["src/lib/sortByName.ts", "src/mocks/**", "**/*.test.{ts,tsx}"],
    plugins: { local },
    rules: { "local/no-bare-name-sort": "error" },
  },
  {
    // Controls, overlays, browser dialogs and date and number formats come
    // from the shared parts (#3267).
    files: ["src/**/*.{ts,tsx}"],
    // The bar, its panel and the search screen are parts of the one frame,
    // drawn nowhere else, so they are shared parts too (#3290). A thumbnail's
    // body is drawn once for a picture and has no control in it: its rows are
    // data under a stylesheet of its own, which the picture carries with it.
    ignores: [
      "src/components/ui/**", "src/components/layout/nav/**", "src/components/layout/TopBar.tsx", "src/components/layout/find/PhoneFind.tsx",
      "src/components/thumbnail/*ThumbnailBody.tsx",
      "src/lib/**", "src/gallery/**", "src/mocks/**", "src/test/**", "**/*.test.{ts,tsx}",
    ],
    plugins: { local },
    rules: { "local/no-one-off-control": "error" },
  },

  {
    // Exempt machine-generated types and test/mock fixtures: these are not
    // hand-maintained component source, so complexity/size budgets are noise
    // there. Kept in sync with the CI lint scope and the doc-stated thresholds.
    files: [
      "src/api/generated/**/*.{ts,tsx}",
      "src/mocks/**/*.{ts,tsx}",
      "**/*.test.{ts,tsx}",
    ],
    rules: {
      "max-lines": "off",
      "max-lines-per-function": "off",
      complexity: "off",
      "sonarjs/cognitive-complexity": "off",
      "sonarjs/no-identical-functions": "off",
      "max-params": "off",
      "import-x/max-dependencies": "off",
    },
  },
);
