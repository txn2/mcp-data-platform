import { MOCKUPS } from "../../isMockups";
import { ago, DANA as SAM, LEE as JORDAN, ME } from "../projectStore";
import type { HandlerType, RunResult } from "@/api/automations/types";

// The automations of the mock portal, one line each: enough for a second page,
// the longest names, and every way an automation can stand.

const ALEX = "david.park@example.com";
const LENA = "emily.watson@example.com";
const KEVIN = "kevin.wilson@example.com";
const GONE = "former.colleague@example.com";
const HERE = Intl.DateTimeFormat().resolvedOptions().timeZone;

/** How the last run went, how many minutes ago, and what it said. */
type Last = [result: RunResult, minutes: number, message?: string];

export interface Seed {
  id: string;
  name: string;
  owner: string;
  starts: HandlerType[];
  cron?: string[];
  zone?: string;
  last?: Last;
  category?: string;
  tags?: string[];
  projects?: string[];
  /** Minutes since it was changed. */
  changed: number;
  description?: string;
  off?: boolean;
  outdated?: boolean;
  instead?: string;
  library?: boolean;
  behind?: boolean;
  paused?: boolean;
  handlersOff?: boolean;
  cannot?: string;
  overdue?: boolean;
  looked?: string;
  code?: string;
  version?: number;
}

const LONG = "Compare the sales, the stock and the returns of all regions and stores with the same week of the year before and send the result to every manager of a region";
const EIGHT = "0 8 * * *";
const r = (id: string, name: string, owner: string, starts: HandlerType[], changed: number, more: Partial<Seed> = {}): Seed => ({ id, name, owner, starts, changed, ...more });

export const SEEDS: Seed[] = [
  r("script-001", "Daily Sales Report", ME, ["schedule"], 400, { code: "daily-sales-report", cron: ["0 7 * * 1"], last: ["done", 1990], category: "reports", tags: ["weekly", "sales"], projects: ["prj_report", "prj_web"], version: 9, description: "Adds up the sales of each store for the week, compares them with the week before, and sends the table to the store managers." }),
  r("au-stock", "Stock levels to the store database", ME, ["schedule"], 3000, { cron: ["*/15 * * * *"], last: ["failed", 10, "The connection “warehouse” did not answer within 30 seconds."], category: "stock", tags: ["stock"], projects: ["prj_report"], description: "Copies the stock of each store to the database that the tills read." }),
  r("au-hours", "Holiday opening hours", ME, ["form", "webhook"], 6100, { last: ["done", 44], category: "stores", projects: ["prj_web"], description: "Asks each store for its opening hours on holidays and puts them on the website." }),
  r("au-late", "Late deliveries", ME, ["schedule", "schedule", "endpoint"], 9000, { cron: ["0 6 * * 1-5", "0 18 * * 5"], last: ["done", 610], category: "suppliers", tags: ["daily"] }),
  r("au-prices", "Supplier price changes", ME, ["webhook", "data"], 14000, { last: ["waiting", 130, "Wants to send 14 changes to “Store system”."], category: "suppliers", projects: ["prj_supplier"], description: "Reads the price file of a supplier and sends the changes to the store system when somebody approves them." }),
  r("au-returns", "Returns summary", ME, ["schedule"], 20000, { cron: ["0 23 * * *"], last: ["running", 3], category: "reports", tags: ["daily"], paused: true }),
  r("script-006", "Date Windows", SAM, [], 15000, { code: "date-windows", library: true, category: "shared", description: "The first and last day of a week, a month and a quarter, and the holidays of each country.", version: 4 }),
  r("au-invoice", "Invoice check", JORDAN, ["watch"], 5000, { last: ["not_responding", 26, "No answer for 2 minutes. Another attempt starts later by itself."], category: "finance", behind: true }),
  r("au-questions", "Customer questions", SAM, ["endpoint", "webhook"], 1200, { last: ["failed", 70, "Line 18: the field “email” is missing in the answer."], category: "stores", projects: ["prj_web"] }),
  r("au-loyalty", "Loyalty points", SAM, ["data"], 700, { last: ["running", 1], category: "stores", tags: ["sales"], projects: ["prj_web"] }),
  r("au-old", "Old stock export", JORDAN, [], 90000, { last: ["done", 88000], category: "stock", outdated: true, instead: "Stock levels to the store database" }),
  r("au-website", "Price list for the website", JORDAN, ["schedule"], 300, { cron: ["0 5 1 * *"], category: "stores", cannot: "The schedule has no value for “store”, which the automation needs now." }),
  r("au-staff", "Staff hours export", ME, ["schedule"], 26000, { cron: ["0 18 * * 5"], last: ["done", 35890], category: "stores", projects: ["prj_report"], off: true }),
  r("script-005", "Nightly Orders Load", SAM, ["schedule"], 52000, { code: "nightly-orders-load", cron: ["0 2 * * *"], last: ["done", 850], category: "reports", tags: ["daily"], projects: ["prj_report"] }),
  r("au-shift", "Send the shift plan", JORDAN, ["schedule"], 33000, { cron: ["0 8 * * 1-5"], last: ["done", 490], category: "stores" }),
  r("au-check", "Returns check", SAM, ["schedule"], 41000, { cron: [EIGHT], last: ["done", 490], category: "reports", tags: ["daily"] }),
  r("au-shop", "Prices for the online shop", ME, ["schedule"], 8200, { cron: [EIGHT], last: ["done", 490], category: "stores", projects: ["prj_web"] }),
  r("au-orders", "Orders of the day", LENA, ["schedule"], 47000, { cron: ["0 8 * * 1-6"], last: ["done", 490], category: "reports", tags: ["daily"] }),
  r("au-receipts", "Load receipts", KEVIN, ["schedule"], 60000, { cron: ["0 9,13,17 * * *"], zone: "America/New_York", last: ["running", 10], category: "finance" }),
  r("au-berlin", "Opening hours for the Berlin store", LENA, ["schedule"], 24000, { cron: ["0 8 * * 1-5"], zone: "Europe/Berlin", last: ["done", 910], category: "stores", projects: ["prj_web"] }),
  r("au-archive", "Clean up the archive", SAM, ["schedule"], 70000, { cron: ["5 16 * * 2"], last: ["done", 10085], category: "stock", overdue: true }),
  r("au-region", "Sales by region", ME, [], 900, { category: "reports", tags: ["weekly", "sales"], description: "Adds up the sales of each region and sends them to its managers.", version: 9 }),
  r("au-month", "Month end for finance", JORDAN, ["schedule"], 90000, { cron: ["0 9 31 * *"], zone: "America/New_York", last: ["done", 75430], category: "finance" }),
  r("au-status", "Status of a delivery", SAM, ["endpoint"], 31000, { category: "suppliers" }),
  r("au-balance", "Loyalty balance", SAM, ["endpoint"], 11000, { category: "stores", tags: ["sales"], projects: ["prj_web"] }),
  r("au-label", "Label for a return", LENA, ["endpoint"], 27000, { category: "stores" }),
  r("au-swap", "Swap a shift", JORDAN, ["endpoint"], 9900, { category: "stores" }),
  r("au-levels", "Check stock levels", ME, ["endpoint"], 45000, { category: "stock", tags: ["stock"], projects: ["prj_supplier"] }),
  r("au-oldshop", "Prices of the old shop", GONE, ["endpoint"], 380000, { category: "stores", handlersOff: true }),
  r("au-sites", "Addresses of sites", ALEX, ["integration"], 98000, { last: ["done", 17200] }),
  r("au-hide", "Hide private phone numbers", ALEX, ["transform"], 40000),
  r("au-limit", "Limit for refunds", ALEX, ["policy"], 40000, { category: "finance" }),
  r("au-message", "Message about new prices", SAM, ["watch"], 15000, { last: ["done", 29000], category: "suppliers", projects: ["prj_supplier"], handlersOff: true }),
  r("au-count", "Stock count of the old shop", GONE, ["data"], 400000, { last: ["done", 380000], category: "stock", cannot: "The file was deleted. Nothing starts this automation any more." }),
  r("au-refunds", "Refunds and returns", ME, ["schedule", "webhook", "endpoint", "policy", "transform", "watch", "data", "integration"], 5600, { cron: ["0 7 * * 1"], last: ["done", 1990], category: "finance", description: "Checks refunds before they are paid, hides the phone numbers of customers, and sums up the returns of the week.", version: 3 }),
  r("au-regions", "Energy use of the regions", ME, Array.from({ length: 20 }, (): HandlerType => "schedule"), 8000, { cron: Array.from({ length: 20 }, (_, i) => `0 ${i + 1} * * 1-5`), last: ["done", 300], category: "reports", tags: ["daily"] }),
  r("script-002", "Dormant Accounts", KEVIN, ["schedule"], 20160, { code: "dormant-accounts", cron: ["30 6 1 * *"], last: ["done", 20000], category: "reports" }),
  r("script-003", "Warehouse Freshness Check", ME, ["schedule"], 11000, { code: "warehouse-freshness", cron: ["0 */2 * * *"], last: ["failed", 95, "The table “orders” has no new rows since yesterday."], category: "reports", looked: "The warehouse was closed for maintenance. It works again on Monday.", version: 5 }),
  r("script-004", "My Margin Check", ME, [], 5200, { code: "my-margin-check", category: "finance" }),
  r("script-007", "Sync Query Templates", SAM, [], 36000, { code: "sync-templates", last: ["done", 9000], category: "shared" }),
  r("script-008", "Audience Export", SAM, ["form", "endpoint"], 2600, { code: "audience-export", last: ["done", 300], category: "stores", version: 5 }),
  ...(MOCKUPS ? [r("au-blocked", "Tell the team about blocked work", ME, ["project"], 500, { last: ["done", 26], category: "stores", projects: ["prj_web"], description: "Sends a message to the channel of the project when a work item is blocked, with the reason and who can help." })] : []),
  r("au-longest", LONG, LENA, ["schedule", "schedule", "schedule", "form", "endpoint", "webhook", "data"], 700, { cron: ["0 6 * * 1-5", "30 23 L * *", "0 12 * * 0"], last: ["failed", 192, `${LONG}. `.repeat(4)], category: "supplier-and-customer-relations", tags: ["a-very-long-tag-that-somebody-typed", "weekly"] }),
  r("au-longword", "weekly_stock_replenishment_and_supplier_forecast_for_every_regional_distribution_center_with_returns_and_seasonal_price_changes", LENA, [], 1400),
];

const ABOUT = ["Sales", "Stock", "Orders", "Staff hours", "Deliveries", "Energy use"];
const TIMES = ["0 6 * * 1-5", "0 * * * *", "0 7 * * 1", "*/15 * * * *"];
const KINDS: HandlerType[][] = [["schedule"], ["schedule"], ["form"], [], ["webhook"]];
for (let i = 0; i < 24; i++) {
  const m = (i * 7919 + 13) % 9973;
  const kind = m % 5;
  SEEDS.push(r(`au-store-${100 + i}`, `${ABOUT[m % 6]} of store ${100 + i}`, [ME, SAM, JORDAN, KEVIN, LENA][m % 5]!, KINDS[kind]!, i * 200 + 30, {
    cron: kind < 2 ? [TIMES[m % 4]!] : undefined,
    last: kind === 2 ? undefined : m % 17 ? ["done", (m % 4000) + 3] : ["failed", (m % 900) + 3, "The file could not be written."],
    category: ["reports", "stock", "stores", "finance"][m % 4],
    projects: m % 3 ? [] : ["prj_report"],
  }));
}

export { ago, GONE, HERE, ME, SAM };
