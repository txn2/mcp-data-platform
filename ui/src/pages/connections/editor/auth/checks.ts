// What a value for signing in may look like, said in the words of the page.

export const wrongHeader = (name: string): string => (/^[\w-]*$/.test(name.trim()) ? "" : "The name of a header has only letters, numbers and dashes.");

/** The headers that the portal writes at each request. */
export const SET_AT_EACH_REQUEST = /^(connection|host|content-length|transfer-encoding|upgrade|keep-alive|te|trailer|proxy-.*)$/i;

/** An address of the web, without anything that has to stay out of it. */
export function wrongAddress(text: string, where = "under “Signs in with”"): string {
  const address = text.trim();
  if (!/^https?:\/\//i.test(address)) return "Start with http:// or https://, such as https://api.example.com.";
  let url: URL;
  try {
    url = new URL(address);
  } catch {
    return "This is not a whole address, such as https://api.example.com.";
  }
  if (url.username || url.password) return `This address has a user or password in it. Take it out, and enter it ${where}.`;
  if (/[?#]/.test(address)) return "Take out the part from the question mark on. An address is readable for every administrator.";
  return "";
}

/** Rights separated by commas or line ends become one line. */
export const tidyRights = (text: string): string => text.trim().replace(/[\s,]+/g, " ");
