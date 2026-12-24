import { RuleTester } from "eslint";
import local from "./index.js";

// local/no-bare-name-sort (#2389): a bare .sort() and any localeCompare are
// refused; a sort given an explicit comparator passes.
const tester = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "module" } });

tester.run("no-bare-name-sort", local.rules["no-bare-name-sort"], {
  valid: [
    "names.sort(compareNames);",
    "rows.sort(byName((r) => r.name));",
    "days.sort((a, b) => a - b);",
    "keys.sort(compareOrdinal).join('');",
    "obj['sort']();",
    "sort();",
  ],
  invalid: [
    { code: "names.sort();", errors: [{ messageId: "bareSort" }] },
    { code: "[...new Set(xs)].sort().map(f);", errors: [{ messageId: "bareSort" }] },
    { code: "list.sort((a, b) => a.name.localeCompare(b.name));", errors: [{ messageId: "localeCompare" }] },
    { code: "a.localeCompare(b, undefined, { numeric: true });", errors: [{ messageId: "localeCompare" }] },
  ],
});

// local/no-one-off-control (#3267): one new one-off of each kind is refused,
// and the message names what to use.
const jsx = new RuleTester({ languageOptions: { ecmaVersion: 2022, sourceType: "module", parserOptions: { ecmaFeatures: { jsx: true } } } });
const refused = (code, messageId) => ({ code, errors: [{ messageId }] });

jsx.run("no-one-off-control", local.rules["no-one-off-control"], {
  valid: [
    "<Button onClick={go}>Save</Button>;",
    "<Table><tbody /></Table>;",
    '<div className="fixed bottom-0" />;',
    '<div className={cn("absolute inset-0", open && "z-10")} />;',
    "const confirm = useConfirm(); confirm('Delete?');",
    "function f({ confirm }) { return confirm(); }",
    "dialog.confirm();",
    "sayCount(3); new Intl.Collator('en');",
  ],
  invalid: [
    ...["button", "select", "textarea", "table"].map((tag) => refused(`<${tag}></${tag}>;`, "control")),
    refused('<input type="checkbox" />;', "control"),
    refused('<div className="fixed inset-0 bg-black/50" />;', "overlay"),
    refused('<div className={cn("fixed z-50", wide && "inset-0")} />;', "overlay"),
    refused("<div className={`fixed inset-0 ${tone}`} />;", "overlay"),
    refused("if (window.confirm('Delete?')) go();", "dialog"),
    refused("alert('Saved');", "dialog"),
    refused("n.toLocaleString('en-US');", "format"),
    refused("new Date(at).toLocaleDateString();", "format"),
    refused("new Intl.NumberFormat('en').format(n);", "format"),
    { code: "<button />;", errors: [{ message: /ui\/button/ }] },
  ],
});
