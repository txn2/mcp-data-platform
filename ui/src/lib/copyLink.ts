import { toast } from "./toast";

/** Copies a text, and says whether it worked: "The name is copied". Where the browser does not copy, it is shown to be copied by hand. */
export function copyText(text: string, what: string, done = `${what} is copied`): void {
  const refused = () => toast({ text: `It could not be copied. ${what} is ${text}` });
  // Outside a secure page the browser has no clipboard at all.
  if (!navigator.clipboard) refused();
  else navigator.clipboard.writeText(text).then(() => toast({ text: done }), refused);
}

/** Copies the whole address behind a link of the portal. */
export const copyLink = (href: string): void => copyText(new URL(href, window.location.href).href, "The link", "Link copied");
