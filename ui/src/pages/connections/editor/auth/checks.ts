// What a value for signing in may look like, said in the words of the page.

export const wrongHeader = (name: string): string => (/^[\w-]*$/.test(name.trim()) ? "" : "A header name can contain only letters, numbers and hyphens.");

/** The headers that the portal writes at each request. */
export const SET_AT_EACH_REQUEST = /^(connection|host|content-length|transfer-encoding|upgrade|keep-alive|te|trailer|proxy-.*)$/i;

/** An address of the web, without anything that has to stay out of it. */
export function wrongAddress(text: string, where = "under “Authentication”"): string {
  const address = text.trim();
  if (!/^https?:\/\//i.test(address)) return "Enter a URL that starts with http:// or https://, such as https://api.example.com.";
  let url: URL;
  try {
    url = new URL(address);
  } catch {
    return "Enter a full URL, such as https://api.example.com.";
  }
  if (url.username || url.password) return `This URL contains a username or password. Remove it and enter it ${where}.`;
  if (/[?#]/.test(address)) return "Remove everything from the question mark. All administrators can see this URL.";
  return "";
}

/** Rights separated by commas or line ends become one line. */
export const tidyRights = (text: string): string => text.trim().replace(/[\s,]+/g, " ");
