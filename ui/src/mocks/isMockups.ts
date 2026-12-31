/** The states approved as mockups need more than the browser tests do. `VITE_MOCKUPS=true` adds it (#3741). */
export const MOCKUPS = import.meta.env["VITE_MOCKUPS"] === "true";
