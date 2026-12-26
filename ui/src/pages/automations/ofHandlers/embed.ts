// The lines that show a form on another website (#2331). The browser test
// frames exactly what the portal hands out.

/** What the page of a form sends to the page around it, with its height (epformpage.HeightMessage). */
const HEIGHT = "mcp-form:height";

const attribute = (text: string) => text.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;");

/** A frame with the form, and the lines that give it the height of its contents. Only this form can set it. */
export function embedCode(page: string, name: string): string {
  return [
    `<iframe src="${attribute(page)}" title="${attribute(name)}" data-platform-form`,
    '  style="width:100%;border:0" loading="lazy"></iframe>',
    "<script>",
    'window.addEventListener("message", function (e) {',
    `  if (e.origin !== ${JSON.stringify(new URL(page).origin)} || !e.data || e.data.type !== ${JSON.stringify(HEIGHT)}) return;`,
    '  document.querySelectorAll("iframe[data-platform-form]").forEach(function (f) {',
    '    if (f.contentWindow === e.source) f.style.height = e.data.height + "px";',
    "  });",
    "});",
    "</script>",
  ].join("\n");
}
