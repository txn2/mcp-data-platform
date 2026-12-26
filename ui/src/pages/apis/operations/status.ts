// What a status of the portal's own operations means, in a sentence (#3460).
const SAYS: Record<string, string> = {
  200: "OK",
  201: "Created",
  202: "Accepted, still in progress",
  204: "OK, no content",
  206: "Partial content",
  302: "Redirect to another URL",
  304: "Not modified",
  400: "Invalid request",
  401: "Not signed in, or invalid key",
  403: "No permission",
  404: "Not found",
  405: "Method not allowed",
  409: "Conflict with the current state",
  410: "Deleted",
  412: "Changed by someone else in the meantime",
  413: "Too large",
  415: "File type not supported",
  422: "Invalid value",
  429: "Too many requests",
  500: "Internal error of the portal",
  501: "Not supported by this portal",
  502: "The connected service did not respond",
  503: "Temporarily not available",
  504: "The connected service timed out",
};

export const sayStatus = (status: string | number): string => SAYS[status] ?? "";
