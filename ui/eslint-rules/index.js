// Local ESLint rules for the portal source.
//
// no-bare-name-sort (#2389): a list of named things is shown in one order
// everywhere, the one `compareNames`/`byName` in src/lib/sortByName.ts give
// (case-insensitive, natural numbers). A bare `.sort()` orders by code unit
// ("Zeta" before "alpha", "conn-10" before "conn-2") and `localeCompare`
// without the shared collator options disagrees with it, so both are refused.
// A sort over data that is not a name (numbers, ISO timestamps, keys joined
// for a stable signature) passes an explicit comparator instead, such as
// `compareOrdinal` or `(a, b) => a - b`.

const MESSAGE_SORT =
  "A bare .sort() orders by code unit. Use compareNames/byName from @/lib/sortByName for names, or pass an explicit comparator (compareOrdinal, (a, b) => a - b) for other data.";
const MESSAGE_LOCALE =
  "localeCompare disagrees with the portal's name order. Use compareNames/byName from @/lib/sortByName for names, or compareOrdinal for keys and timestamps.";

function calleeProperty(node) {
  const callee = node.callee;
  if (callee.type !== "MemberExpression" || callee.computed) return null;
  return callee.property.type === "Identifier" ? callee.property.name : null;
}

const noBareNameSort = {
  meta: {
    type: "problem",
    docs: {
      description: "Refuse a bare .sort() and localeCompare; names sort through @/lib/sortByName.",
    },
    schema: [],
    messages: { bareSort: MESSAGE_SORT, localeCompare: MESSAGE_LOCALE },
  },
  create(context) {
    return {
      CallExpression(node) {
        const name = calleeProperty(node);
        if (name === "sort" && node.arguments.length === 0) {
          context.report({ node, messageId: "bareSort" });
        } else if (name === "localeCompare") {
          context.report({ node, messageId: "localeCompare" });
        }
      },
    };
  },
};

// no-one-off-control (#3267): the shared components in src/components/ui are
// the only place a control is drawn by hand. A page that draws its own button
// or formats its own date looks and works a little differently from the rest,
// so each is refused with the name of the part to use. Nothing is exempt in
// eslint-suppressions.json, and `make ratchet-check` keeps it so.

const CONTROLS = {
  button: "Button from @/components/ui/button",
  input: "a field from @/components/ui/text-field, choice-field, date-field or quantity-field, or Input from @/components/ui/input",
  select: "SelectField from @/components/ui/choice-field, or PickOneField from @/components/ui/picker for a long list",
  textarea: "TextField with lines from @/components/ui/text-field, or Textarea from @/components/ui/textarea",
  table: "DataTable from @/components/renderers/DataTable, or Table from @/components/ui/table",
};
const FORMATTERS = new Set(["toLocaleString", "toLocaleDateString", "toLocaleTimeString"]);
const BROWSER_DIALOGS = new Set(["confirm", "alert", "prompt"]);

/** The text of a className, as far as it is written out. */
function writtenClasses(value) {
  if (!value) return "";
  if (value.type === "Literal") return String(value.value);
  if (value.type === "JSXExpressionContainer") return writtenClasses(value.expression);
  if (value.type === "TemplateLiteral") return value.quasis.map((q) => q.value.raw).join(" ");
  if (value.type === "CallExpression") return value.arguments.map(writtenClasses).join(" ");
  if (value.type === "LogicalExpression") return writtenClasses(value.right);
  if (value.type === "ConditionalExpression") return `${writtenClasses(value.consequent)} ${writtenClasses(value.alternate)}`;
  return "";
}

/** confirm(...) and window.confirm(...), unless the file has a confirm of its own. */
function browserDialog(node, context) {
  const { callee } = node;
  if (callee.type === "MemberExpression") {
    return callee.object.type === "Identifier" && callee.object.name === "window" && BROWSER_DIALOGS.has(calleeProperty(node));
  }
  if (callee.type !== "Identifier" || !BROWSER_DIALOGS.has(callee.name)) return false;
  for (let scope = context.sourceCode.getScope(node); scope; scope = scope.upper) {
    if (scope.set.get(callee.name)?.defs.length) return false;
  }
  return true;
}

const noOneOffControl = {
  meta: {
    type: "problem",
    docs: { description: "Refuse a control, overlay, browser dialog or date and number format made in place." },
    schema: [],
    messages: {
      control: "A <{{tag}}> drawn by hand. Use {{use}}.",
      overlay: "An overlay built by hand. Use Sheet from @/components/ui/sheet, which handles focus, Escape and phones, or ExpandedView from @/components/ui/expanded-view for a page's content over the whole window.",
      dialog: "The browser's own {{name}}. Use ConfirmDialog from @/components/ConfirmDialog.",
      format: "A date or number formatted in place. Use When or Count from @/components/ui/values, or sayWhen, sayDuration and sayCount from @/lib/values.",
    },
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        const tag = node.name.type === "JSXIdentifier" ? node.name.name : "";
        if (Object.hasOwn(CONTROLS, tag)) context.report({ node, messageId: "control", data: { tag, use: CONTROLS[tag] } });
      },
      JSXAttribute(node) {
        if (node.name.name !== "className") return;
        const classes = writtenClasses(node.value).split(/\s+/);
        if (classes.includes("fixed") && classes.includes("inset-0")) context.report({ node, messageId: "overlay" });
      },
      CallExpression(node) {
        if (browserDialog(node, context)) {
          context.report({ node, messageId: "dialog", data: { name: calleeProperty(node) ?? node.callee.name } });
        } else if (FORMATTERS.has(calleeProperty(node))) {
          context.report({ node, messageId: "format" });
        }
      },
      NewExpression(node) {
        const { callee } = node;
        if (callee.type === "MemberExpression" && callee.object.type === "Identifier" && callee.object.name === "Intl" && /^(DateTime|Number)Format$/.test(callee.property.name)) {
          context.report({ node, messageId: "format" });
        }
      },
    };
  },
};

export default {
  meta: { name: "eslint-plugin-local" },
  rules: { "no-bare-name-sort": noBareNameSort, "no-one-off-control": noOneOffControl },
};
