// The pages that Settings opens. Each is where its settings can be seen at work.

export const PLACES = {
  approvals: "/approvals",
  apis: "/admin/api-catalogs",
  applicationDatabases: "/admin/connections?f.kind=appdb",
  automations: "/admin/automations",
  connections: "/admin/connections",
  deliveryHistory: "/admin/audit/delivery",
  failedRuns: "/admin/automations/runs?f.result=failed",
  feedback: "/feedback#general",
  inbox: "/feedback",
  personas: "/admin/personas",
  platformFeedback: "/admin/platform-feedback",
  sites: "/sites",
  storage: "/admin/storage",
  suggestions: "/knowledge/insights?f.status=waiting",
  webhooks: "/admin/webhooks",
} as const;

const id = encodeURIComponent;
export const toConnection = (kind: string, name: string) => `/admin/connections/${id(kind)}/${id(name)}`;
export const toAutomation = (automation: string) => `/admin/automations/${id(automation)}`;
export const toApproval = (request: string) => `/approvals/${id(request)}`;
export const toCatalog = (catalog: string) => `/admin/api-catalogs/${id(catalog)}`;
export const toInsight = (insight: string) => `/knowledge/insights/${id(insight)}`;
export const toDeliveriesOf = (channel: string) => `${PLACES.deliveryHistory}?f.ch=${id(channel)}`;
export const toEndpoint = (name: string) => `/admin/automations/endpoints/${id(name)}`;
export const toRun = (automation: string, run: string) => `${toAutomation(automation)}/runs/${id(run)}`;
