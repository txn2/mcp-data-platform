// What a status of the portal's own operations means, in a sentence (#3460).
const SAYS: Record<string, string> = {
  200: "It worked",
  201: "It was created",
  202: "It was accepted and is worked on",
  204: "It worked. The answer is empty",
  206: "A part of the file",
  302: "It sends you on to another address",
  304: "Nothing changed since you read it",
  400: "The request is not right",
  401: "You are not signed in, or the key is wrong",
  403: "You may not do this",
  404: "Not found",
  405: "This method is not possible",
  409: "It conflicts with what is there now",
  410: "It was deleted",
  412: "Someone changed it in the meantime",
  413: "It is too large",
  415: "This kind of file is not possible",
  422: "A value is not right",
  429: "Too many requests",
  500: "The portal has a problem",
  501: "This portal does not have it",
  502: "The connected service did not answer",
  503: "Not available right now",
  504: "The connected service took too long",
};

export const sayStatus = (status: string | number): string => SAYS[status] ?? "";
