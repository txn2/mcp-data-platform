import { http, passthrough } from "msw";
import { setupWorker } from "msw/browser";
import { seedLogs } from "./data/logStore";
import { handlers } from "./handlers";

seedLogs();

/**
 * The portal's own files, as Vite serves them one by one. They come first, so
 * a file is not compared with every mocked address: that took most of the time
 * a page needed to open.
 */
const files = ["/portal/src/*", "/portal/node_modules/*", "/portal/@*"].map((path) => http.get(path, () => passthrough()));

export const worker = setupWorker(...files, ...handlers);
