import { resourceLinkHandlers } from "./handlers/resourceLinks";
import type { Asset, Share } from "@/api/portal/types";
import { http, HttpResponse } from "msw";
import { agentSessions } from "./data/audit";
import { mockPersonaDetails } from "./data/personas";
import { mockSystemInfo, mockTools, mockConnections } from "./data/system";
import { mockToolSchemas } from "./data/tools";
import { mockShares, mockSharedWithMe } from "./data/assets";
import { versionsForAsset } from "./data/assetVersions";
import { apiCatalogHandlers } from "./handlers/apiCatalogs";
import { calendarHandlers } from "./handlers/calendar";
import { catalogKnowledgeHandlers } from "./handlers/catalogKnowledge";
import { catalogHandlers } from "./handlers/catalogs";
import { apiChangeHandlers } from "./handlers/apiChanges";
import { apiReferenceHandlers } from "./handlers/apiReference";
import { promptHandlers } from "./handlers/prompts";
import { apiBrowseHandlers } from "./handlers/apis";
import { sharedHandlers } from "./handlers/shared";
import { changeHandlers } from "./handlers/changes";
import { chatHandlers } from "./handlers/chats";
import { textHandlers } from "./handlers/texts";
import { dashboardHandlers } from "./handlers/dashboard";
import { toolHandlers } from "./handlers/tools";
import { deliveryHandlers } from "./handlers/deliveries";
import { eventHandlers } from "./handlers/events";
import { indexingHandlers } from "./handlers/indexing";
import { insightHandlers } from "./handlers/insights";
import { knowledgePageHandlers } from "./handlers/knowledgePages";
import { knowledgeSearchHandlers } from "./handlers/knowledgeSearch";
import { knowledgeChangeHandlers } from "./handlers/knowledgeChanges";
import { memoryRecordHandlers } from "./handlers/memories";
import { userHandlers } from "./handlers/users";
import { apiKeyHandlers } from "./handlers/apiKeys";
import { accessUserHandlers } from "./handlers/accessUsers";
import { peopleHandlers } from "./handlers/people";
import { connectionEditorHandlers } from "./handlers/connectionEditor";
import { connectionListHandlers } from "./handlers/connectionList";
import { connectionHandlerHandlers } from "./handlers/connectionHandlers";
import { connectionPageHandlers } from "./handlers/connectionPage";
import { connectionRuleHandlers } from "./handlers/connectionRules";
import { connectionSchemaHandlers } from "./handlers/connectionSchema";
import { appdbHandlers } from "./handlers/appdb";
import { appDataHandlers } from "./handlers/appData";
import { jobHandlers } from "./handlers/appJobs";
import { appMoveHandlers } from "./handlers/appMoves";
import { appPartHandlers } from "./handlers/appParts";
import { appHandlers } from "./handlers/apps";
import { projectHandlers } from "./handlers/projects";
import { projectItemHandlers } from "./handlers/projectItems";
import { projectListHandlers } from "./handlers/projectLists";
import { projectPageHandlers } from "./handlers/projectPages";
import { projectSecretHandlers } from "./handlers/projectSecrets";
import { projectPlanHandlers } from "./handlers/projectPlan";
import { projectTimelineHandlers } from "./handlers/projectTimeline";
import { projectTopicHandlers } from "./handlers/projectTopics";
import { projectWorkHandlers } from "./handlers/projectWork";
import { attributeWorkHandlers } from "./handlers/attributeWork";
import { logHandlers } from "./handlers/logs";
import { projectHandlerHandlers } from "./handlers/projectHandlers";
import { savedReportHandlers } from "./handlers/savedReports";
import { attributeHandlers, attributeHits, findWork } from "./handlers/attributes";
import { sitePageHandlers } from "./handlers/site";
import { siteTextHandlers } from "./handlers/site/addresses";
import { approvalHandlers } from "./handlers/approvals";
import { homeHandlers } from "./handlers/home";
import { inboxHandlers } from "./handlers/inbox";
import { threadHandlers } from "./handlers/threads";
import { automationHandlers } from "./handlers/automations";
import { activityHandlers } from "./handlers/activity";
import { sessionHandlers } from "./handlers/sessions";
import { callHandlers } from "./handlers/calls";
import { assetRefHandlers } from "./handlers/assetRefs";
import { producerHandlers } from "./handlers/producers";
import { oauthClientHandlers } from "./handlers/oauthClients";
import { secretHandlers } from "./handlers/secrets";
import { platformFeedbackHandlers } from "./handlers/platformFeedback";
import { fileListHandlers } from "./handlers/fileLists";
import { fileHandlers } from "./handlers/files";
import { fileShareHandlers } from "./handlers/fileShares";
import { personaHandlers } from "./handlers/personas";
import { allAssets as portalAssets, sharedPermissions } from "./data/assetStore";
import { assetListHandlers } from "./handlers/assetLists";
import { assetPageHandlers } from "./handlers/assetPage";
import { ownerHandlers } from "./handlers/owners";
import { tagHandlers } from "./handlers/tags";
import { collectionListHandlers } from "./handlers/collectionLists";
import { tidyListHandlers } from "./handlers/tidyLists";
import { libraryHandlers } from "./handlers/library";
import { inServerOrder } from "./handlers/searchOrder";
import { sharedItemsHandlers } from "./handlers/sharedItems";
import { viewHandlers } from "./handlers/views";
import { bulkHandlers } from "./handlers/bulk";
import { ownSettingsHandlers } from "./handlers/ownSettings";
import { desktopHandlers } from "./handlers/desktop";
import { mockDesktopOffer } from "./data/desktopStore";
import { webhookEditorHandlers } from "./handlers/webhookEditor";
import { webhookHandlers } from "./handlers/webhooks";
import { endpointHandlers } from "./handlers/endpoints";
import { EMBED_HOSTS, mockUploadLimit } from "./data/settings";
import { settingsHandlers } from "./handlers/settings";
import { storageHandlers } from "./handlers/storage";
import { fileTableHandlers } from "./handlers/fileTables";
import { scratchTableHandlers } from "./handlers/scratchTables";
import { catalogAdminHandlers } from "./handlers/catalogAdmin";
import { platformCatalogHandlers } from "./handlers/catalog";
import { definitionHandlers } from "./handlers/definitions";
import { assetMarkHandlers, filterByMarks, lockedAssetHandlers } from "./handlers/assetMarks";
import { publishedVersionHandlers } from "./handlers/publishedVersion";
import { mockContent } from "./data/content";
import { collectionFacts, collectionNamed } from "./data/collectionStore";
import { mockAllCollections, mockCollections, mockSharedCollections } from "./data/collections";
import { mockTableConnections } from "./data/tables";


const ADMIN_BASE = "/api/v1/admin";

const PORTAL_BASE = "/api/v1/portal";

// ---------------------------------------------------------------------------
// Portal helpers
// ---------------------------------------------------------------------------

/** A listing row: the summary in the captures' place. */
function assetListRow(asset: Asset) {
  const { provenance, ...rest } = asset;
  const captures = provenance?.captures ?? [];
  const newest = captures[captures.length - 1];
  return {
    ...rest,
    provenance_summary: {
      captures: captures.length,
      calls: captures.reduce((n: number, c) => n + (c.calls?.length ?? 0), 0),
      first_captured_at: captures[0]?.captured_at,
      last_captured_at: newest?.captured_at,
      last_tool: newest?.tool,
      last_session_id: newest?.session_id,
    },
  };
}

const thumbnailStore = new Map<string, ArrayBuffer>();

/** How long the mock's stand-in for the platform's renderer takes to draw a tile. */
const MOCK_RENDER_MS = 1_500;

/**
 * The light-scheme colors of the static thumbnail fixtures, and the dark ones
 * a capture of the same document would carry. They are the tokens the real
 * capturer draws with (components/thumbnail/schemes.ts), so a recolored fixture
 * stands in for the dark capture rather than inventing a second document.
 *
 * Several pairs are each other's inverse (#0f172a and #f8fafc swap), so the
 * substitution has to be a single pass over the document. Applying the rules in
 * turn would let a later one rewrite what an earlier one produced and land the
 * fixture back on a light color.
 */
const STATIC_THUMBNAIL_DARK_TOKENS: Record<string, string> = {
  white: "#131a25",
  "#ffffff": "#131a25",
  "#f0f2f5": "#131a25",
  "#f8fafc": "#0f172a",
  "#f1f5f9": "#1e293b",
  "#e2e8f0": "#334155",
  "#0f172a": "#f8fafc",
  "#1e293b": "#e2e8f0",
  "#334155": "#cbd5e1",
  "#64748b": "#94a3b8",
};

/** A static fixture recolored to the dark scheme. */
function darkenStaticThumbnail(svg: string): string {
  return svg.replace(
    /#[0-9a-fA-F]{6}\b|\bwhite\b/g,
    (token) => STATIC_THUMBNAIL_DARK_TOKENS[token.toLowerCase()] ?? token,
  );
}

/**
 * A collection with its items enriched the way the store's join enriches them
 * (getItemsBySections): each item carries the asset's name, content type, both
 * capture keys and both capture versions, so a tile can pick the variant the
 * reader's color mode needs (#1468).
 */
function withItemAssetFields<T extends { sections?: unknown[] }>(coll: T): T {
  return {
    ...coll,
    sections: ((coll.sections ?? []) as Record<string, unknown>[]).map((s) => ({
      ...s,
      items: ((s.items ?? []) as Record<string, unknown>[]).map((item) => {
        const asset = portalAssets.find((a) => a.id === item.asset_id);
        return {
          ...item,
          asset_name: item.asset_name ?? asset?.name,
          asset_content_type: item.asset_content_type ?? asset?.content_type,
          asset_description: item.asset_description ?? asset?.description,
          asset_thumbnail_s3_key: asset?.thumbnail_s3_key,
          asset_thumbnail_dark_s3_key: asset?.thumbnail_dark_s3_key,
          asset_thumbnail_version: asset?.thumbnail_version,
          asset_thumbnail_dark_version: asset?.thumbnail_dark_version,
        };
      }),
    })),
  };
}

/**
 * The thumbnail bytes for an asset and variant, or null when none exist.
 *
 * A dark request falls back to the light capture, which is what the server
 * does for a content type that carries its own colors and stores one image for
 * both modes.
 */
function serveThumbnail(id: string, variant: string | null): HttpResponse<BodyInit> | null {
  const dark = variant === "dark";
  const buffer = dark ? (thumbnailStore.get(`${id}:dark`) ?? thumbnailStore.get(id)) : thumbnailStore.get(id);
  if (buffer) {
    return new HttpResponse(buffer, { headers: { "Content-Type": "image/png" } });
  }
  const staticSvg = STATIC_THUMBNAILS[id];
  if (staticSvg) {
    const body = dark ? darkenStaticThumbnail(staticSvg) : staticSvg;
    return new HttpResponse(body, { headers: { "Content-Type": "image/svg+xml" } });
  }
  return null;
}

const STATIC_THUMBNAILS: Record<string, string> = {
  // ast-oneline is the single-line HTML report (#1839), settled at version 1.
  "ast-oneline": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="#ffffff"/>
<text x="20" y="40" font-family="system-ui" font-size="18" font-weight="600" fill="#1f2933">Q3 Regional Sales Review</text>
<rect x="20" y="70" width="80" height="48" rx="6" fill="#f5f7fa"/><rect x="112" y="70" width="80" height="48" rx="6" fill="#f5f7fa"/>
<rect x="204" y="70" width="80" height="48" rx="6" fill="#f5f7fa"/><rect x="296" y="70" width="80" height="48" rx="6" fill="#f5f7fa"/>
<rect x="30" y="160" width="70" height="110" rx="3" fill="#2563eb"/><rect x="120" y="190" width="70" height="80" rx="3" fill="#2563eb"/>
<rect x="210" y="200" width="70" height="70" rx="3" fill="#2563eb"/><rect x="300" y="225" width="70" height="45" rx="3" fill="#2563eb"/>
</svg>`,
  // ast-002 is the SVG pipeline chart. Without an entry here its thumbnail
  // request 404s, so every collection containing it composited one tile short
  // and the queue had a failing fetch in the middle of its run.
  "ast-002": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="#f8fafc"/>
<text x="16" y="28" font-family="system-ui" font-size="13" font-weight="700" fill="#0f172a">Sales Pipeline</text>
<text x="16" y="44" font-family="system-ui" font-size="8" fill="#64748b">Current quarter stages</text>
<rect x="16" y="60" width="368" height="34" rx="4" fill="#3b82f6"/>
<text x="28" y="82" font-family="system-ui" font-size="11" font-weight="600" fill="white">Leads: 1,240</text>
<rect x="40" y="102" width="320" height="34" rx="4" fill="#6366f1"/>
<text x="52" y="124" font-family="system-ui" font-size="11" font-weight="600" fill="white">Qualified: 680</text>
<rect x="64" y="144" width="272" height="34" rx="4" fill="#8b5cf6"/>
<text x="76" y="166" font-family="system-ui" font-size="11" font-weight="600" fill="white">Proposal: 310</text>
<rect x="88" y="186" width="224" height="34" rx="4" fill="#a855f7"/>
<text x="100" y="208" font-family="system-ui" font-size="11" font-weight="600" fill="white">Negotiation: 145</text>
<rect x="112" y="228" width="176" height="34" rx="4" fill="#22c55e"/>
<text x="124" y="250" font-family="system-ui" font-size="11" font-weight="600" fill="white">Won: 82</text>
</svg>`,
  "ast-deck": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="#ffffff"/>
<text x="200" y="128" text-anchor="middle" font-family="system-ui" font-size="30" font-weight="700" fill="#1a1d24">Q3 regional review</text>
<text x="200" y="164" text-anchor="middle" font-family="system-ui" font-size="12" fill="#5b6270">Revenue, stores and the one decision for Q4</text>
<path d="M378 270 l6 6 l-6 6" fill="none" stroke="#1f3a93" stroke-width="2"/>
</svg>`,
  "ast-001": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<defs><linearGradient id="hdr1" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#1e293b"/><stop offset="100%" stop-color="#334155"/></linearGradient></defs>
<rect width="400" height="300" fill="#f0f2f5"/>
<rect x="0" y="0" width="400" height="45" fill="url(#hdr1)"/>
<text x="15" y="20" font-family="system-ui" font-size="10" font-weight="700" fill="white">Q4 2025 Revenue Dashboard</text>
<text x="15" y="33" font-family="system-ui" font-size="6" fill="#94a3b8">Generated from warehouse data</text>
<rect x="330" y="10" width="55" height="16" rx="8" fill="#22c55e" opacity="0.2"/><text x="340" y="21" font-family="system-ui" font-size="6" font-weight="600" fill="#22c55e">LIVE DATA</text>
<rect x="10" y="52" width="92" height="48" rx="5" fill="white" stroke="#e2e8f0"/>
<rect x="10" y="52" width="92" height="3" rx="1" fill="#3b82f6"/>
<text x="16" y="67" font-family="system-ui" font-size="5" fill="#94a3b8">TOTAL REVENUE</text>
<text x="16" y="85" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">$4.2M</text>
<text x="65" y="67" font-family="system-ui" font-size="5" fill="#16a34a">+12.3%</text>
<rect x="107" y="52" width="92" height="48" rx="5" fill="white" stroke="#e2e8f0"/>
<rect x="107" y="52" width="92" height="3" rx="1" fill="#8b5cf6"/>
<text x="113" y="67" font-family="system-ui" font-size="5" fill="#94a3b8">AVG ORDER</text>
<text x="113" y="85" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">$847</text>
<rect x="204" y="52" width="92" height="48" rx="5" fill="white" stroke="#e2e8f0"/>
<rect x="204" y="52" width="92" height="3" rx="1" fill="#10b981"/>
<text x="210" y="67" font-family="system-ui" font-size="5" fill="#94a3b8">TOTAL ORDERS</text>
<text x="210" y="85" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">4,958</text>
<rect x="301" y="52" width="92" height="48" rx="5" fill="white" stroke="#e2e8f0"/>
<rect x="301" y="52" width="92" height="3" rx="1" fill="#f59e0b"/>
<text x="307" y="67" font-family="system-ui" font-size="5" fill="#94a3b8">RETURN RATE</text>
<text x="307" y="85" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">3.2%</text>
<rect x="10" y="108" width="185" height="90" rx="5" fill="white" stroke="#e2e8f0"/>
<text x="16" y="122" font-family="system-ui" font-size="7" font-weight="700" fill="#0f172a">Revenue by Region</text>
<text x="16" y="140" font-family="system-ui" font-size="6" fill="#334155">West</text><rect x="50" y="134" width="120" height="8" rx="2" fill="#3b82f6"/><text x="174" y="141" font-family="system-ui" font-size="5" fill="#64748b">$1.54M</text>
<text x="16" y="154" font-family="system-ui" font-size="6" fill="#334155">East</text><rect x="50" y="148" width="98" height="8" rx="2" fill="#6366f1"/><text x="152" y="155" font-family="system-ui" font-size="5" fill="#64748b">$1.26M</text>
<text x="16" y="168" font-family="system-ui" font-size="6" fill="#334155">Central</text><rect x="50" y="162" width="69" height="8" rx="2" fill="#8b5cf6"/><text x="123" y="169" font-family="system-ui" font-size="5" fill="#64748b">$890K</text>
<text x="16" y="182" font-family="system-ui" font-size="6" fill="#334155">South</text><rect x="50" y="176" width="50" height="8" rx="2" fill="#a78bfa"/><text x="104" y="183" font-family="system-ui" font-size="5" fill="#64748b">$640K</text>
<rect x="205" y="108" width="185" height="90" rx="5" fill="white" stroke="#e2e8f0"/>
<text x="211" y="122" font-family="system-ui" font-size="7" font-weight="700" fill="#0f172a">Top Products</text>
<text x="211" y="140" font-family="system-ui" font-size="6" fill="#334155">Enterprise Suite Pro</text><text x="360" y="140" font-family="system-ui" font-size="5" fill="#16a34a">Trending</text>
<text x="211" y="154" font-family="system-ui" font-size="6" fill="#334155">CloudSync Platform</text><text x="360" y="154" font-family="system-ui" font-size="5" fill="#16a34a">Trending</text>
<text x="211" y="168" font-family="system-ui" font-size="6" fill="#334155">DataVault Storage</text><text x="360" y="168" font-family="system-ui" font-size="5" fill="#3b82f6">Stable</text>
<text x="211" y="182" font-family="system-ui" font-size="6" fill="#334155">Analytics Core</text><text x="360" y="182" font-family="system-ui" font-size="5" fill="#16a34a">Trending</text>
<rect x="10" y="206" width="383" height="85" rx="5" fill="white" stroke="#e2e8f0"/>
<text x="16" y="220" font-family="system-ui" font-size="7" font-weight="700" fill="#0f172a">Monthly Revenue Trend</text>
<polyline points="30,270 60,265 90,258 120,260 150,250 180,245 210,240 240,235 270,228 300,220 330,210 360,200" fill="none" stroke="#3b82f6" stroke-width="2"/>
<line x1="30" y1="275" x2="370" y2="275" stroke="#e2e8f0"/>
<text x="30" y="285" font-family="system-ui" font-size="5" fill="#94a3b8">Jan</text>
<text x="120" y="285" font-family="system-ui" font-size="5" fill="#94a3b8">Apr</text>
<text x="210" y="285" font-family="system-ui" font-size="5" fill="#94a3b8">Jul</text>
<text x="300" y="285" font-family="system-ui" font-size="5" fill="#94a3b8">Oct</text>
</svg>`,
  "ast-003": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="white"/>
<text x="16" y="24" font-family="system-ui" font-size="12" font-weight="700" fill="#0f172a">Weekly Inventory Report</text>
<text x="16" y="40" font-family="system-ui" font-size="7" fill="#64748b">Week of 4/15/2026</text>
<text x="16" y="62" font-family="system-ui" font-size="9" font-weight="600" fill="#1e293b">Summary</text>
<rect x="16" y="70" width="200" height="14" fill="#f1f5f9" rx="2"/>
<text x="20" y="80" font-family="monospace" font-size="6" font-weight="600" fill="#334155">Metric</text>
<text x="100" y="80" font-family="monospace" font-size="6" font-weight="600" fill="#334155">Value</text>
<text x="155" y="80" font-family="monospace" font-size="6" font-weight="600" fill="#334155">Change</text>
<text x="20" y="96" font-family="monospace" font-size="6" fill="#334155">Total SKUs</text><text x="100" y="96" font-family="monospace" font-size="6" fill="#334155">12,450</text><text x="155" y="96" font-family="monospace" font-size="6" fill="#16a34a">+120</text>
<text x="20" y="110" font-family="monospace" font-size="6" fill="#334155">In Stock</text><text x="100" y="110" font-family="monospace" font-size="6" fill="#334155">11,200</text><text x="155" y="110" font-family="monospace" font-size="6" fill="#16a34a">+95</text>
<text x="20" y="124" font-family="monospace" font-size="6" fill="#334155">Low Stock</text><text x="100" y="124" font-family="monospace" font-size="6" fill="#334155">890</text><text x="155" y="124" font-family="monospace" font-size="6" fill="#ef4444">-30</text>
<text x="20" y="138" font-family="monospace" font-size="6" fill="#334155">Out of Stock</text><text x="100" y="138" font-family="monospace" font-size="6" fill="#334155">360</text><text x="155" y="138" font-family="monospace" font-size="6" fill="#ef4444">+55</text>
<text x="16" y="164" font-family="system-ui" font-size="9" font-weight="600" fill="#1e293b">Warehouse Breakdown</text>
<text x="16" y="180" font-family="system-ui" font-size="7" fill="#334155">West Distribution Center</text>
<rect x="16" y="186" width="160" height="6" rx="2" fill="#10b981" opacity="0.7"/>
<text x="180" y="192" font-family="system-ui" font-size="6" fill="#64748b">94% stocked</text>
<text x="16" y="206" font-family="system-ui" font-size="7" fill="#334155">East Distribution Center</text>
<rect x="16" y="212" width="140" height="6" rx="2" fill="#3b82f6" opacity="0.7"/>
<text x="160" y="218" font-family="system-ui" font-size="6" fill="#64748b">87% stocked</text>
<text x="16" y="238" font-family="system-ui" font-size="7" fill="#334155">Central Warehouse</text>
<rect x="16" y="244" width="120" height="6" rx="2" fill="#f59e0b" opacity="0.7"/>
<text x="140" y="250" font-family="system-ui" font-size="6" fill="#64748b">78% stocked</text>
</svg>`,
  "ast-005": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="white"/>
<text x="16" y="24" font-family="system-ui" font-size="11" font-weight="700" fill="#0f172a">Customer Segmentation Analysis</text>
<text x="16" y="40" font-family="system-ui" font-size="7" fill="#64748b">Purchasing behavior patterns by segment</text>
<rect x="16" y="52" width="368" height="16" fill="#f1f5f9" rx="2"/>
<text x="22" y="63" font-family="system-ui" font-size="6" font-weight="600" fill="#334155">Segment</text>
<text x="120" y="63" font-family="system-ui" font-size="6" font-weight="600" fill="#334155">Customers</text>
<text x="200" y="63" font-family="system-ui" font-size="6" font-weight="600" fill="#334155">Avg Spend</text>
<text x="280" y="63" font-family="system-ui" font-size="6" font-weight="600" fill="#334155">Frequency</text>
<text x="350" y="63" font-family="system-ui" font-size="6" font-weight="600" fill="#334155">Trend</text>
<text x="22" y="82" font-family="system-ui" font-size="7" fill="#334155">Champions</text><text x="120" y="82" font-family="system-ui" font-size="7" fill="#334155">8,420</text><text x="200" y="82" font-family="system-ui" font-size="7" fill="#334155">$2,340</text><text x="280" y="82" font-family="system-ui" font-size="7" fill="#334155">Weekly</text><text x="350" y="82" font-family="system-ui" font-size="6" fill="#16a34a">+12%</text>
<text x="22" y="100" font-family="system-ui" font-size="7" fill="#334155">Loyal Customers</text><text x="120" y="100" font-family="system-ui" font-size="7" fill="#334155">15,680</text><text x="200" y="100" font-family="system-ui" font-size="7" fill="#334155">$890</text><text x="280" y="100" font-family="system-ui" font-size="7" fill="#334155">Bi-weekly</text><text x="350" y="100" font-family="system-ui" font-size="6" fill="#16a34a">+5%</text>
<text x="22" y="118" font-family="system-ui" font-size="7" fill="#334155">Potential Loyalists</text><text x="120" y="118" font-family="system-ui" font-size="7" fill="#334155">22,100</text><text x="200" y="118" font-family="system-ui" font-size="7" fill="#334155">$420</text><text x="280" y="118" font-family="system-ui" font-size="7" fill="#334155">Monthly</text><text x="350" y="118" font-family="system-ui" font-size="6" fill="#3b82f6">+2%</text>
<text x="22" y="136" font-family="system-ui" font-size="7" fill="#334155">At Risk</text><text x="120" y="136" font-family="system-ui" font-size="7" fill="#334155">5,200</text><text x="200" y="136" font-family="system-ui" font-size="7" fill="#334155">$180</text><text x="280" y="136" font-family="system-ui" font-size="7" fill="#334155">Quarterly</text><text x="350" y="136" font-family="system-ui" font-size="6" fill="#ef4444">-8%</text>
<text x="22" y="154" font-family="system-ui" font-size="7" fill="#334155">Hibernating</text><text x="120" y="154" font-family="system-ui" font-size="7" fill="#334155">12,840</text><text x="200" y="154" font-family="system-ui" font-size="7" fill="#334155">$65</text><text x="280" y="154" font-family="system-ui" font-size="7" fill="#334155">Rare</text><text x="350" y="154" font-family="system-ui" font-size="6" fill="#ef4444">-15%</text>
<rect x="16" y="170" width="180" height="120" rx="5" fill="#f8fafc" stroke="#e2e8f0"/>
<text x="22" y="186" font-family="system-ui" font-size="7" font-weight="600" fill="#0f172a">Segment Distribution</text>
<circle cx="90" cy="240" r="40" fill="none" stroke="#6366f1" stroke-width="20" stroke-dasharray="25 75" stroke-dashoffset="0"/>
<circle cx="90" cy="240" r="40" fill="none" stroke="#3b82f6" stroke-width="20" stroke-dasharray="24 76" stroke-dashoffset="-25"/>
<circle cx="90" cy="240" r="40" fill="none" stroke="#10b981" stroke-width="20" stroke-dasharray="34 66" stroke-dashoffset="-49"/>
</svg>`,
  "ast-006": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="white"/>
<text x="16" y="24" font-family="system-ui" font-size="12" font-weight="700" fill="#0f172a">Data Quality Summary</text>
<text x="16" y="40" font-family="system-ui" font-size="7" fill="#64748b">Last updated: 4/15/2026</text>
<text x="16" y="62" font-family="system-ui" font-size="9" font-weight="600" fill="#1e293b">Overall Health</text>
<rect x="16" y="70" width="300" height="14" fill="#f1f5f9" rx="2"/>
<text x="22" y="80" font-family="monospace" font-size="6" font-weight="600" fill="#334155">Score</text>
<text x="70" y="80" font-family="monospace" font-size="6" font-weight="600" fill="#334155">Category</text>
<text x="160" y="80" font-family="monospace" font-size="6" font-weight="600" fill="#334155">Details</text>
<text x="22" y="96" font-family="system-ui" font-size="7" font-weight="700" fill="#16a34a">94%</text><text x="70" y="96" font-family="system-ui" font-size="7" fill="#334155">Completeness</text><text x="160" y="96" font-family="system-ui" font-size="6" fill="#64748b">6% null values in optional fields</text>
<text x="22" y="112" font-family="system-ui" font-size="7" font-weight="700" fill="#16a34a">99%</text><text x="70" y="112" font-family="system-ui" font-size="7" fill="#334155">Uniqueness</text><text x="160" y="112" font-family="system-ui" font-size="6" fill="#64748b">12 duplicate records found in staging</text>
<text x="22" y="128" font-family="system-ui" font-size="7" font-weight="700" fill="#16a34a">97%</text><text x="70" y="128" font-family="system-ui" font-size="7" fill="#334155">Timeliness</text><text x="160" y="128" font-family="system-ui" font-size="6" fill="#64748b">All pipelines within SLA</text>
<text x="22" y="144" font-family="system-ui" font-size="7" font-weight="700" fill="#f59e0b">88%</text><text x="70" y="144" font-family="system-ui" font-size="7" fill="#334155">Accuracy</text><text x="160" y="144" font-family="system-ui" font-size="6" fill="#64748b">3 tables flagged for review</text>
<text x="16" y="170" font-family="system-ui" font-size="9" font-weight="600" fill="#1e293b">Flagged Tables</text>
<rect x="16" y="178" width="300" height="20" rx="4" fill="#fef2f2" stroke="#fecaca"/>
<text x="22" y="192" font-family="monospace" font-size="7" fill="#dc2626">analytics.daily_sales</text><text x="200" y="192" font-family="system-ui" font-size="6" fill="#dc2626">Missing data for stores 401-405</text>
<rect x="16" y="204" width="300" height="20" rx="4" fill="#fffbeb" stroke="#fed7aa"/>
<text x="22" y="218" font-family="monospace" font-size="7" fill="#d97706">inventory.levels</text><text x="200" y="218" font-family="system-ui" font-size="6" fill="#d97706">Duplicate rows for WH-07</text>
<rect x="16" y="230" width="300" height="20" rx="4" fill="#fffbeb" stroke="#fed7aa"/>
<text x="22" y="244" font-family="monospace" font-size="7" fill="#d97706">finance.price_adjustments</text><text x="200" y="244" font-family="system-ui" font-size="6" fill="#d97706">12 negative discount amounts</text>
</svg>`,
  "ast-007": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="#f7fafc"/>
<rect x="0" y="0" width="400" height="40" fill="#1a365d"/>
<text x="15" y="18" font-family="system-ui" font-size="9" font-weight="700" fill="white">ACME Corp Sales Dashboard</text>
<text x="15" y="30" font-family="system-ui" font-size="6" fill="#a0aec0">Annual Performance Overview</text>
<rect x="10" y="48" width="120" height="44" rx="4" fill="white" stroke="#e2e8f0"/>
<text x="16" y="62" font-family="system-ui" font-size="5" fill="#718096">Revenue YTD</text>
<text x="16" y="80" font-family="system-ui" font-size="14" font-weight="800" fill="#1a365d">$5.37M</text>
<rect x="140" y="48" width="120" height="44" rx="4" fill="white" stroke="#e2e8f0"/>
<text x="146" y="62" font-family="system-ui" font-size="5" fill="#718096">Stores Active</text>
<text x="146" y="80" font-family="system-ui" font-size="14" font-weight="800" fill="#1a365d">1.50M</text>
<rect x="270" y="48" width="120" height="44" rx="4" fill="white" stroke="#e2e8f0"/>
<text x="276" y="62" font-family="system-ui" font-size="5" fill="#718096">Avg Transaction</text>
<text x="276" y="80" font-family="system-ui" font-size="14" font-weight="800" fill="#1a365d">$3.59</text>
<rect x="10" y="100" width="250" height="100" rx="4" fill="white" stroke="#e2e8f0"/>
<text x="16" y="114" font-family="system-ui" font-size="7" font-weight="600" fill="#2d3748">Revenue by Region</text>
<rect x="20" y="124" width="100" height="8" rx="2" fill="#1a365d"/><text x="124" y="131" font-family="system-ui" font-size="5" fill="#718096">Midwest $1.2M</text>
<rect x="20" y="138" width="80" height="8" rx="2" fill="#2b6cb0"/><text x="104" y="145" font-family="system-ui" font-size="5" fill="#718096">West $980K</text>
<rect x="20" y="152" width="70" height="8" rx="2" fill="#3182ce"/><text x="94" y="159" font-family="system-ui" font-size="5" fill="#718096">East $870K</text>
<rect x="20" y="166" width="55" height="8" rx="2" fill="#e53e3e"/><text x="79" y="173" font-family="system-ui" font-size="5" fill="#718096">South $640K</text>
<rect x="270" y="100" width="120" height="100" rx="4" fill="white" stroke="#e2e8f0"/>
<text x="276" y="114" font-family="system-ui" font-size="7" font-weight="600" fill="#2d3748">Category Mix</text>
<circle cx="330" cy="160" r="30" fill="none" stroke="#1a365d" stroke-width="15" stroke-dasharray="30 70"/>
<circle cx="330" cy="160" r="30" fill="none" stroke="#e53e3e" stroke-width="15" stroke-dasharray="20 80" stroke-dashoffset="-30"/>
<circle cx="330" cy="160" r="30" fill="none" stroke="#38a169" stroke-width="15" stroke-dasharray="25 75" stroke-dashoffset="-50"/>
</svg>`,
  "ast-004": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<defs><linearGradient id="bg4" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#f0f4ff"/><stop offset="100%" stop-color="#f0fdf4"/></linearGradient></defs>
<rect width="400" height="300" fill="url(#bg4)"/>
<text x="20" y="24" font-family="system-ui" font-size="11" font-weight="700" fill="#312e81">ACME Corp Store Performance</text>
<text x="20" y="38" font-family="system-ui" font-size="7" fill="#94a3b8">Q1 2026 Consolidated Metrics</text>
<rect x="15" y="48" width="118" height="55" rx="6" fill="white" stroke="#e2e8f0"/>
<rect x="15" y="48" width="118" height="3" rx="1" fill="#6366f1"/>
<text x="22" y="64" font-family="system-ui" font-size="6" fill="#94a3b8" text-transform="uppercase">REVENUE</text>
<text x="22" y="82" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">$1.54M</text>
<text x="22" y="95" font-family="system-ui" font-size="6" fill="#16a34a">+15.2%</text>
<rect x="140" y="48" width="118" height="55" rx="6" fill="white" stroke="#e2e8f0"/>
<rect x="140" y="48" width="118" height="3" rx="1" fill="#3b82f6"/>
<text x="147" y="64" font-family="system-ui" font-size="6" fill="#94a3b8">TRANSACTIONS</text>
<text x="147" y="82" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">12,847</text>
<text x="147" y="95" font-family="system-ui" font-size="6" fill="#16a34a">+8.3%</text>
<rect x="265" y="48" width="118" height="55" rx="6" fill="white" stroke="#e2e8f0"/>
<rect x="265" y="48" width="118" height="3" rx="1" fill="#f59e0b"/>
<text x="272" y="64" font-family="system-ui" font-size="6" fill="#94a3b8">AVG BASKET</text>
<text x="272" y="82" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">$119.80</text>
<text x="272" y="95" font-family="system-ui" font-size="6" fill="#dc2626">-2.1%</text>
<rect x="15" y="112" width="118" height="55" rx="6" fill="white" stroke="#e2e8f0"/>
<rect x="15" y="112" width="118" height="3" rx="1" fill="#10b981"/>
<text x="22" y="128" font-family="system-ui" font-size="6" fill="#94a3b8">FOOTFALL</text>
<text x="22" y="146" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">45,200</text>
<text x="22" y="159" font-family="system-ui" font-size="6" fill="#16a34a">+11.7%</text>
<rect x="140" y="112" width="118" height="55" rx="6" fill="white" stroke="#e2e8f0"/>
<rect x="140" y="112" width="118" height="3" rx="1" fill="#8b5cf6"/>
<text x="147" y="128" font-family="system-ui" font-size="6" fill="#94a3b8">CONVERSION</text>
<text x="147" y="146" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">28.4%</text>
<text x="147" y="159" font-family="system-ui" font-size="6" fill="#16a34a">+3.2%</text>
<rect x="265" y="112" width="118" height="55" rx="6" fill="white" stroke="#e2e8f0"/>
<rect x="265" y="112" width="118" height="3" rx="1" fill="#06b6d4"/>
<text x="272" y="128" font-family="system-ui" font-size="6" fill="#94a3b8">RETURN RATE</text>
<text x="272" y="146" font-family="system-ui" font-size="16" font-weight="800" fill="#0f172a">2.8%</text>
<text x="272" y="159" font-family="system-ui" font-size="6" fill="#16a34a">-0.5%</text>
<rect x="15" y="178" width="368" height="110" rx="6" fill="white" stroke="#e2e8f0"/>
<text x="22" y="195" font-family="system-ui" font-size="8" font-weight="700" fill="#0f172a">Top Selling Categories</text>
<text x="22" y="216" font-family="system-ui" font-size="7" fill="#334155">Electronics</text>
<rect x="100" y="209" width="136" height="10" rx="3" fill="#6366f1" opacity="0.8"/>
<text x="240" y="217" font-family="system-ui" font-size="7" font-weight="600" fill="#0f172a">34%</text>
<text x="22" y="234" font-family="system-ui" font-size="7" fill="#334155">Home &amp; Garden</text>
<rect x="100" y="227" width="88" height="10" rx="3" fill="#10b981" opacity="0.8"/>
<text x="192" y="235" font-family="system-ui" font-size="7" font-weight="600" fill="#0f172a">22%</text>
<text x="22" y="252" font-family="system-ui" font-size="7" fill="#334155">Sporting Goods</text>
<rect x="100" y="245" width="72" height="10" rx="3" fill="#f59e0b" opacity="0.8"/>
<text x="176" y="253" font-family="system-ui" font-size="7" font-weight="600" fill="#0f172a">18%</text>
<text x="22" y="270" font-family="system-ui" font-size="7" fill="#334155">Seasonal</text>
<rect x="100" y="263" width="60" height="10" rx="3" fill="#ef4444" opacity="0.8"/>
<text x="164" y="271" font-family="system-ui" font-size="7" font-weight="600" fill="#0f172a">15%</text>
</svg>`,
  "ast-008": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="#f8fafc"/>
<text x="20" y="24" font-family="system-ui" font-size="10" font-weight="700" fill="#0f172a">Regional Sales Summary</text>
<text x="20" y="38" font-family="system-ui" font-size="7" fill="#64748b">Quarterly sales by region</text>
<rect x="15" y="48" width="370" height="20" fill="#f1f5f9" rx="2"/>
<text x="22" y="61" font-family="monospace" font-size="7" font-weight="600" fill="#334155">Region</text>
<text x="100" y="61" font-family="monospace" font-size="7" font-weight="600" fill="#334155">Quarter</text>
<text x="180" y="61" font-family="monospace" font-size="7" font-weight="600" fill="#334155">Revenue</text>
<text x="270" y="61" font-family="monospace" font-size="7" font-weight="600" fill="#334155">Units</text>
<text x="340" y="61" font-family="monospace" font-size="7" font-weight="600" fill="#334155">Growth</text>
<line x1="15" y1="68" x2="385" y2="68" stroke="#e2e8f0"/>
<text x="22" y="84" font-family="monospace" font-size="7" fill="#334155">West</text>
<text x="100" y="84" font-family="monospace" font-size="7" fill="#334155">Q4-2025</text>
<text x="180" y="84" font-family="monospace" font-size="7" fill="#334155">$1,540,000</text>
<text x="270" y="84" font-family="monospace" font-size="7" fill="#334155">1,820</text>
<text x="340" y="84" font-family="monospace" font-size="7" fill="#16a34a">+15.2%</text>
<line x1="15" y1="90" x2="385" y2="90" stroke="#f1f5f9"/>
<text x="22" y="106" font-family="monospace" font-size="7" fill="#334155">East</text>
<text x="100" y="106" font-family="monospace" font-size="7" fill="#334155">Q4-2025</text>
<text x="180" y="106" font-family="monospace" font-size="7" fill="#334155">$1,260,000</text>
<text x="270" y="106" font-family="monospace" font-size="7" fill="#334155">1,488</text>
<text x="340" y="106" font-family="monospace" font-size="7" fill="#16a34a">+11.8%</text>
<line x1="15" y1="112" x2="385" y2="112" stroke="#f1f5f9"/>
<text x="22" y="128" font-family="monospace" font-size="7" fill="#334155">Central</text>
<text x="100" y="128" font-family="monospace" font-size="7" fill="#334155">Q4-2025</text>
<text x="180" y="128" font-family="monospace" font-size="7" fill="#334155">$890,000</text>
<text x="270" y="128" font-family="monospace" font-size="7" fill="#334155">1,050</text>
<text x="340" y="128" font-family="monospace" font-size="7" fill="#16a34a">+9.4%</text>
<line x1="15" y1="134" x2="385" y2="134" stroke="#f1f5f9"/>
<text x="22" y="150" font-family="monospace" font-size="7" fill="#334155">South</text>
<text x="100" y="150" font-family="monospace" font-size="7" fill="#334155">Q4-2025</text>
<text x="180" y="150" font-family="monospace" font-size="7" fill="#334155">$640,000</text>
<text x="270" y="150" font-family="monospace" font-size="7" fill="#334155">600</text>
<text x="340" y="150" font-family="monospace" font-size="7" fill="#16a34a">+7.1%</text>
<line x1="15" y1="156" x2="385" y2="156" stroke="#f1f5f9"/>
<text x="22" y="172" font-family="monospace" font-size="7" fill="#334155">Northwest</text>
<text x="100" y="172" font-family="monospace" font-size="7" fill="#334155">Q4-2025</text>
<text x="180" y="172" font-family="monospace" font-size="7" fill="#334155">$510,000</text>
<text x="270" y="172" font-family="monospace" font-size="7" fill="#334155">520</text>
<text x="340" y="172" font-family="monospace" font-size="7" fill="#16a34a">+6.8%</text>
<line x1="15" y1="178" x2="385" y2="178" stroke="#f1f5f9"/>
<text x="22" y="194" font-family="monospace" font-size="7" fill="#334155">Southeast</text>
<text x="100" y="194" font-family="monospace" font-size="7" fill="#334155">Q4-2025</text>
<text x="180" y="194" font-family="monospace" font-size="7" fill="#334155">$438,000</text>
<text x="270" y="194" font-family="monospace" font-size="7" fill="#334155">480</text>
<text x="340" y="194" font-family="monospace" font-size="7" fill="#16a34a">+5.3%</text>
<line x1="15" y1="200" x2="385" y2="200" stroke="#f1f5f9"/>
<text x="22" y="216" font-family="monospace" font-size="7" fill="#334155">Midwest</text>
<text x="100" y="216" font-family="monospace" font-size="7" fill="#334155">Q4-2025</text>
<text x="180" y="216" font-family="monospace" font-size="7" fill="#334155">$372,000</text>
<text x="270" y="216" font-family="monospace" font-size="7" fill="#334155">410</text>
<text x="340" y="216" font-family="monospace" font-size="7" fill="#16a34a">+4.1%</text>
<line x1="15" y1="222" x2="385" y2="222" stroke="#f1f5f9"/>
<text x="22" y="238" font-family="monospace" font-size="7" fill="#334155">Southwest</text>
<text x="100" y="238" font-family="monospace" font-size="7" fill="#334155">Q4-2025</text>
<text x="180" y="238" font-family="monospace" font-size="7" fill="#334155">$350,000</text>
<text x="270" y="238" font-family="monospace" font-size="7" fill="#334155">390</text>
<text x="340" y="238" font-family="monospace" font-size="7" fill="#16a34a">+3.8%</text>
</svg>`,

  "ast-009": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="#ffffff"/>
<text x="16" y="24" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan></text>
<text x="16" y="37" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;</tspan><tspan fill="#0369a1">&quot;generated_at&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#047857">&quot;2026-08-19T06:00:00Z&quot;</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="50" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;</tspan><tspan fill="#0369a1">&quot;window&quot;</tspan><tspan fill="#6b7280">:&#160;{</tspan></text>
<text x="16" y="63" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;from&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#047857">&quot;2026-08-12&quot;</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="76" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;to&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#047857">&quot;2026-08-18&quot;</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="89" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;grain&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#047857">&quot;day&quot;</tspan></text>
<text x="16" y="102" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;},</tspan></text>
<text x="16" y="115" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;</tspan><tspan fill="#0369a1">&quot;totals&quot;</tspan><tspan fill="#6b7280">:&#160;{</tspan></text>
<text x="16" y="128" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;revenue&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#6d28d9">1284900.55</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="141" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;orders&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#6d28d9">18422</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="154" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;refunds&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#6d28d9">214</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="167" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;refund_rate&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#6d28d9">0.0116</tspan></text>
<text x="16" y="180" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;},</tspan></text>
<text x="16" y="193" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;</tspan><tspan fill="#0369a1">&quot;stores&quot;</tspan><tspan fill="#6b7280">:&#160;[</tspan></text>
<text x="16" y="206" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;{</tspan></text>
<text x="16" y="219" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;id&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#047857">&quot;STR-014&quot;</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="232" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;name&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#047857">&quot;Downtown&quot;</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="245" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;revenue&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#6d28d9">412300.1</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="258" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;orders&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#6d28d9">5921</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="271" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;open&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#b45309">true</tspan><tspan fill="#6b7280">,</tspan></text>
<text x="16" y="284" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">&#160;&#160;&#160;&#160;&#160;&#160;</tspan><tspan fill="#0369a1">&quot;manager&quot;</tspan><tspan fill="#6b7280">:&#160;</tspan><tspan fill="#b45309">null</tspan></text>
</svg>`,

  "ast-010": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="#ffffff"/>
<text x="26" y="24" font-family="monospace" font-size="8" text-anchor="end" fill="#6b7280">1</text>
<text x="34" y="24" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan><tspan fill="#0369a1">&quot;event&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;checkout_started&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;ts&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;2026-08-18T14:02:11Z&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;store&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;STR-014&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;cart_value&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#6d28d9">128.4</tspan><tspan fill="#6b7280">}</tspan></text>
<text x="26" y="39" font-family="monospace" font-size="8" text-anchor="end" fill="#6b7280">2</text>
<text x="34" y="39" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan><tspan fill="#0369a1">&quot;event&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;payment_authorized&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;ts&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;2026-08-18T14:02:44Z&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;store&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;STR-014&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;amount&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#6d28d9">128.4</tspan><tspan fill="#6b7280">}</tspan></text>
<text x="26" y="54" font-family="monospace" font-size="8" text-anchor="end" fill="#6b7280">3</text>
<text x="34" y="54" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan><tspan fill="#0369a1">&quot;event&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;checkout_completed&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;ts&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;2026-08-18T14:02:51Z&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;store&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;STR-014&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;order_id&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;ORD-99120&quot;</tspan><tspan fill="#6b7280">}</tspan></text>
<text x="26" y="69" font-family="monospace" font-size="8" text-anchor="end" fill="#6b7280">4</text>
<text x="34" y="69" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan><tspan fill="#0369a1">&quot;event&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;checkout_started&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;ts&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;2026-08-18T14:05:02Z&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;store&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;STR-027&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;cart_value&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#6d28d9">64.99</tspan><tspan fill="#6b7280">}</tspan></text>
<text x="26" y="84" font-family="monospace" font-size="8" text-anchor="end" fill="#6b7280">5</text>
<text x="34" y="84" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan><tspan fill="#0369a1">&quot;event&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;payment_declined&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;ts&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;2026-08-18T14:05:30Z&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;store&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;STR-027&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;retryable&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#b45309">true</tspan><tspan fill="#6b7280">}</tspan></text>
<text x="26" y="99" font-family="monospace" font-size="8" text-anchor="end" fill="#6b7280">6</text>
<text x="34" y="99" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan><tspan fill="#0369a1">&quot;event&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;checkout_abandoned&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;ts&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;2026-08-18T14:09:30Z&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;store&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;STR-027&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;order_id&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#b45309">null</tspan><tspan fill="#6b7280">}</tspan></text>
<text x="26" y="114" font-family="monospace" font-size="8" text-anchor="end" fill="#6b7280">7</text>
<text x="34" y="114" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan><tspan fill="#0369a1">&quot;event&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;checkout_started&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;ts&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;2026-08-18T14:11:17Z&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;store&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;STR-031&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;cart_value&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#6d28d9">902.15</tspan><tspan fill="#6b7280">}</tspan></text>
<text x="26" y="129" font-family="monospace" font-size="8" text-anchor="end" fill="#6b7280">8</text>
<text x="34" y="129" font-family="monospace" font-size="8" xml:space="preserve"><tspan fill="#6b7280">{</tspan><tspan fill="#0369a1">&quot;event&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;checkout_completed&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;ts&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;2026-08-18T14:12:03Z&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;store&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;STR-031&quot;</tspan><tspan fill="#6b7280">,</tspan><tspan fill="#0369a1">&quot;coupon&quot;</tspan><tspan fill="#6b7280">:</tspan><tspan fill="#047857">&quot;FALL10&quot;</tspan><tspan fill="#6b7280">}</tspan></text>
</svg>`,

  "ast-ext-002": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="#f8fafc"/>
<text x="20" y="24" font-family="system-ui" font-size="10" font-weight="700" fill="#0f172a">API Latency Report</text>
<text x="20" y="38" font-family="system-ui" font-size="7" fill="#64748b">Response times by endpoint</text>
<rect x="15" y="48" width="370" height="18" fill="#f1f5f9" rx="2"/>
<text x="22" y="60" font-family="monospace" font-size="7" font-weight="600" fill="#334155">Endpoint</text>
<text x="150" y="60" font-family="monospace" font-size="7" font-weight="600" fill="#334155">p50</text>
<text x="210" y="60" font-family="monospace" font-size="7" font-weight="600" fill="#334155">p95</text>
<text x="270" y="60" font-family="monospace" font-size="7" font-weight="600" fill="#334155">p99</text>
<text x="330" y="60" font-family="monospace" font-size="7" font-weight="600" fill="#334155">Status</text>
<text x="22" y="82" font-family="monospace" font-size="7" fill="#334155">/api/v1/query</text>
<text x="150" y="82" font-family="monospace" font-size="7" fill="#334155">45ms</text>
<text x="210" y="82" font-family="monospace" font-size="7" fill="#334155">120ms</text>
<text x="270" y="82" font-family="monospace" font-size="7" fill="#334155">340ms</text>
<rect x="330" y="74" width="24" height="12" rx="6" fill="#dcfce7"/><text x="335" y="83" font-family="system-ui" font-size="6" fill="#16a34a">OK</text>
<text x="22" y="100" font-family="monospace" font-size="7" fill="#334155">/api/v1/search</text>
<text x="150" y="100" font-family="monospace" font-size="7" fill="#334155">32ms</text>
<text x="210" y="100" font-family="monospace" font-size="7" fill="#334155">89ms</text>
<text x="270" y="100" font-family="monospace" font-size="7" fill="#334155">210ms</text>
<rect x="330" y="92" width="24" height="12" rx="6" fill="#dcfce7"/><text x="335" y="101" font-family="system-ui" font-size="6" fill="#16a34a">OK</text>
<text x="22" y="118" font-family="monospace" font-size="7" fill="#334155">/api/v1/browse</text>
<text x="150" y="118" font-family="monospace" font-size="7" fill="#334155">28ms</text>
<text x="210" y="118" font-family="monospace" font-size="7" fill="#334155">65ms</text>
<text x="270" y="118" font-family="monospace" font-size="7" fill="#334155">150ms</text>
<rect x="330" y="110" width="24" height="12" rx="6" fill="#dcfce7"/><text x="335" y="119" font-family="system-ui" font-size="6" fill="#16a34a">OK</text>
<text x="22" y="136" font-family="monospace" font-size="7" fill="#334155">/api/v1/export</text>
<text x="150" y="136" font-family="monospace" font-size="7" fill="#334155">890ms</text>
<text x="210" y="136" font-family="monospace" font-size="7" fill="#f59e0b">2.1s</text>
<text x="270" y="136" font-family="monospace" font-size="7" fill="#ef4444">4.8s</text>
<rect x="330" y="128" width="30" height="12" rx="6" fill="#fef9c3"/><text x="333" y="137" font-family="system-ui" font-size="6" fill="#ca8a04">WARN</text>
</svg>`,
  // res-001 is the SQL Style Guide, a markdown resource. A managed resource's
  // tile is a capture exactly as an asset's is (#1554), and its own page now
  // shows that tile beside a Recapture control (#1568): without an entry here
  // both surfaces document a placeholder.
  "res-001": `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300" viewBox="0 0 400 300">
<rect width="400" height="300" fill="white"/>
<text x="16" y="30" font-family="system-ui" font-size="15" font-weight="700" fill="#0f172a">SQL Style Guide</text>
<text x="16" y="50" font-family="system-ui" font-size="8" fill="#64748b">Formatting and naming conventions for all data teams</text>
<text x="16" y="76" font-family="system-ui" font-size="10" font-weight="600" fill="#1e293b">Naming</text>
<text x="16" y="92" font-family="system-ui" font-size="8" fill="#334155">Tables are plural and snake_case: daily_sales, store_inventory.</text>
<text x="16" y="106" font-family="system-ui" font-size="8" fill="#334155">A column that holds an identifier ends in _id, and nothing else does.</text>
<text x="16" y="130" font-family="system-ui" font-size="10" font-weight="600" fill="#1e293b">Common table expressions</text>
<rect x="16" y="138" width="368" height="58" rx="4" fill="#f1f5f9"/>
<text x="24" y="154" font-family="monospace" font-size="8" fill="#334155">WITH recent_orders AS (</text>
<text x="24" y="168" font-family="monospace" font-size="8" fill="#334155">  SELECT store_id, total FROM analytics.daily_sales</text>
<text x="24" y="182" font-family="monospace" font-size="8" fill="#334155">  WHERE order_date &gt;= CURRENT_DATE - INTERVAL '30' DAY</text>
<text x="16" y="216" font-family="system-ui" font-size="10" font-weight="600" fill="#1e293b">Join ordering</text>
<text x="16" y="232" font-family="system-ui" font-size="8" fill="#334155">Put the largest table first and let the planner reorder from there.</text>
<text x="16" y="246" font-family="system-ui" font-size="8" fill="#334155">Every join names its keys; a natural join is never used.</text>
<text x="16" y="270" font-family="system-ui" font-size="8" fill="#64748b">Aliases are the table's initials, lowercase, and never a single letter.</text>
</svg>`,
};

/** Who lets editors share, by asset (#2940): on unless turned off. */
const editorsShare: Record<string, boolean> = {};

const portalShares: Record<string, Share[]> = JSON.parse(
  JSON.stringify(mockShares),
);
let shareCounter = 100;

function parseDuration(s: string): number {
  const match = s.match(/^(\d+)(h|m|s)$/);
  if (!match) return 24 * 60 * 60 * 1000;
  const [, val, unit] = match;
  const n = parseInt(val!, 10);
  switch (unit) {
    case "h":
      return n * 60 * 60 * 1000;
    case "m":
      return n * 60 * 1000;
    case "s":
      return n * 1000;
    default:
      return 24 * 60 * 60 * 1000;
  }
}

// ---------------------------------------------------------------------------
// Handlers — combined admin + portal
// ---------------------------------------------------------------------------


/** What the analyst may see, where localStorage["mock-portal"] says so: {"automations":false}. */
const mockPortalAccess = () => JSON.parse(globalThis.localStorage?.getItem("mock-portal") ?? "{}") as object;

/** Whether the mock portal is signed in as a non-admin analyst rather than
 * the administrator: the phone-width suite (#2463) sets
 * localStorage["mock-persona"] to "analyst" before the portal loads. */
function mockSignedInAsAnalyst(): boolean {
  try {
    return globalThis.localStorage?.getItem("mock-persona") === "analyst";
  } catch {
    return false;
  }
}

export const handlers = [
  ...fileTableHandlers,
  ...scratchTableHandlers,
  // Personas and file shares (#2257, #2258). First, because
  // /api/v1/resources/shared-with-me would otherwise be read as a resource id.
  ...personaHandlers,
  ...fileShareHandlers,
  ...siteTextHandlers,
  // The Dashboard, ahead of /admin/audit/events/:id.
  ...dashboardHandlers,
  // The handlers of connections and the calls to try on them, ahead of the calls.
  ...connectionHandlerHandlers,
  ...connectionRuleHandlers,
  ...toolHandlers,
  ...eventHandlers,
  ...indexingHandlers,
  ...deliveryHandlers,
  // Upload and download links (#2844, #2847), ahead of /api/v1/resources/:id.
  ...resourceLinkHandlers,
  // An asset the reader cannot open, for links to one (#2432).
  ...lockedAssetHandlers,
  // A person's library (#2504, #2509).
  ...assetListHandlers,
  ...assetPageHandlers,
  ...ownerHandlers,
  ...tagHandlers,
  ...collectionListHandlers,
  ...tidyListHandlers,
  ...libraryHandlers,
  ...sharedItemsHandlers,
  // Saved views (#2505).
  ...viewHandlers,
  // Insights, changesets and memories (#3338 to #3341), ahead of the older routes under /knowledge.
  ...insightHandlers,
  ...knowledgePageHandlers,
  ...knowledgeSearchHandlers,
  ...knowledgeChangeHandlers,
  ...memoryRecordHandlers,
  // Bulk actions and the tag list (#2507, #2508), ahead of /assets/:id.
  ...bulkHandlers,

  // =========================================================================
  // Public (unauthenticated)
  // =========================================================================

  http.get(`${ADMIN_BASE}/public/branding`, () =>
    HttpResponse.json({
      name: mockSystemInfo.name,
      version: mockSystemInfo.version,
      portal_title: mockSystemInfo.portal_title,
      brand_name: mockSystemInfo.brand_name,
      brand_url: mockSystemInfo.brand_url,
      version_url: mockSystemInfo.version_url,
      oidc_button_label: "", // empty -> portal falls back to the default "Sign in with your work account"
      portal_logo: mockSystemInfo.portal_logo,
      portal_logo_light: mockSystemInfo.portal_logo_light,
      portal_logo_dark: mockSystemInfo.portal_logo_dark,
      oidc_enabled: false,
      login_redirect: false,
      allow_api_key_login: true,
      ...mockDesktopOffer(mockSystemInfo.brand_name ?? ""),
    }),
  ),

  // The platform's own OpenAPI document. Served from the same public mux as
  // the Swagger UI over it (pkg/admin/handler.go, docsPrefix), which is why
  // the API Reference page can read it without a session of its own.

  // =========================================================================
  // Portal — /me (mock: return admin user)
  // =========================================================================

  http.get(`${PORTAL_BASE}/me`, () =>
    HttpResponse.json({
      user_id: "sarah.chen@example.com",
      email: "sarah.chen@example.com",
      // localStorage["mock-unverified"] = "on": the sign-in service has not verified the address.
      ...(localStorage.getItem("mock-unverified") === "on" ? { email: "sarah.chen-1f2e3d4c@unverified.local", unverified_email: "sarah.chen@example.com" } : {}),
      // The phone-width suite signs in as a non-admin too (#2463); it sets
      // this key before the portal loads.
      ...(mockSignedInAsAnalyst()
        ? { roles: ["analyst"], is_admin: false, persona: "analyst", write_persona_folders: ["analyst"], portal: { knowledge: "read", ...mockPortalAccess() } }
        : { roles: ["admin"], is_admin: true, persona: "admin", write_persona_folders: ["admin"] }),
      tools: [
        "trino_query",
        "trino_describe_table",
        "trino_browse",
        "trino_explain",
        "trino_execute",
        "search",
        "fetch",
        "s3_list",
        "s3_object",
        "memory_capture",
        // An analyst does not review insights or write pages.
        ...(mockSignedInAsAnalyst() ? [] : ["apply_knowledge"]),
        "save_asset",
        "manage_asset",
        // localStorage["mock-scripts"] = "off": an analyst who only reads and runs automations.
        ...(localStorage.getItem("mock-scripts") === "off" ? [] : ["manage_script"]),
      ],
      csrf_token: "mock-csrf-token",
      // What this deployment accepts for a resource upload (#1628), as Admin >
      // Settings > Resources has it (#3572).
      max_upload_bytes: mockUploadLimit(),
      embed_hosts: EMBED_HOSTS,
      automations: true,
    }),
  ),


  // =========================================================================
  // Admin API
  // =========================================================================

  http.get(`${ADMIN_BASE}/system/info`, () => HttpResponse.json(mockSystemInfo)),

  http.get(`${ADMIN_BASE}/tools`, () =>
    HttpResponse.json({ tools: mockTools, total: mockTools.length }),
  ),

  http.get(`${ADMIN_BASE}/connections`, () =>
    HttpResponse.json({
      connections: mockConnections,
      total: mockConnections.length,
    }),
  ),

  // One persona's decision about a tool, deny rules first, as the server reads them.
  http.post(`${ADMIN_BASE}/personas/:name/test-access`, async ({ params, request }) => {
    const detail = mockPersonaDetails[params["name"] as string];
    if (!detail) return new HttpResponse(null, { status: 404 });
    const { tool_name: tool = "" } = (await request.json()) as { tool_name?: string };
    const matches = (pattern: string) =>
      pattern === "*" || pattern === tool || (pattern.endsWith("*") && tool.startsWith(pattern.slice(0, -1)));
    const denied = detail.deny_tools.find(matches);
    if (denied) return HttpResponse.json({ allowed: false, matched_pattern: denied, source: "deny" });
    const allowed = detail.allow_tools.find(matches);
    return HttpResponse.json(allowed ? { allowed: true, matched_pattern: allowed, source: "allow" } : { allowed: false, source: "default" });
  }),

  // =========================================================================
  // Admin — Assets
  // =========================================================================

  http.get(`${ADMIN_BASE}/assets`, ({ request }) => {
    const url = new URL(request.url);
    const search = url.searchParams.get("search")?.toLowerCase();
    const limit = parseInt(url.searchParams.get("limit") ?? "50", 10);
    const offset = parseInt(url.searchParams.get("offset") ?? "0", 10);

    let filtered = portalAssets.filter((a) => !a.deleted_at);
    if (search) {
      filtered = filtered.filter(
        (a) =>
          a.name.toLowerCase().includes(search) ||
          (a.description ?? "").toLowerCase().includes(search) ||
          a.owner_email.toLowerCase().includes(search) ||
          a.owner_id.toLowerCase().includes(search) ||
          a.tags.some((t: string) => t.toLowerCase().includes(search)),
      );
    }

    const page = filtered.slice(offset, offset + limit);
    return HttpResponse.json({
      data: page.map(assetListRow),
      total: filtered.length,
      limit,
      offset,
    });
  }),
  // Admin collections (#1292): no owner filter, so the agent-owned collection
  // the portal list cannot see is served here.
  http.get(`${ADMIN_BASE}/collections`, ({ request }) => {
    const url = new URL(request.url);
    const search = url.searchParams.get("search")?.toLowerCase();
    const limit = parseInt(url.searchParams.get("limit") ?? "50", 10);
    const offset = parseInt(url.searchParams.get("offset") ?? "0", 10);

    let filtered = mockAllCollections.filter((c) => !c.deleted_at);
    if (search) {
      filtered = filtered.filter(
        (c) =>
          c.name.toLowerCase().includes(search) ||
          c.description?.toLowerCase().includes(search) ||
          c.owner_email.toLowerCase().includes(search),
      );
    }

    return HttpResponse.json({
      data: filtered.slice(offset, offset + limit),
      total: filtered.length,
      limit,
      offset,
      share_summaries: { "col-001": { has_user_share: true, has_public_link: false } },
    });
  }),

  http.get(`${ADMIN_BASE}/collections/:id`, ({ params }) => {
    const coll = mockAllCollections.find((c) => c.id === params.id);
    if (!coll) {
      return HttpResponse.json({ detail: "Not found" }, { status: 404 });
    }
    if (coll.deleted_at) {
      return HttpResponse.json({ detail: "Gone" }, { status: 410 });
    }
    return HttpResponse.json(withItemAssetFields(coll));
  }),

  http.put(`${ADMIN_BASE}/collections/:id`, async ({ params, request }) => {
    const coll = mockAllCollections.find((c) => c.id === params.id && !c.deleted_at);
    if (!coll) {
      return HttpResponse.json({ detail: "Not found" }, { status: 404 });
    }
    const body = (await request.json()) as Record<string, unknown>;
    if (body.name !== undefined) coll.name = body.name as string;
    if (body.description !== undefined) coll.description = body.description as string;
    coll.updated_at = new Date().toISOString();
    return HttpResponse.json(coll);
  }),

  http.delete(`${ADMIN_BASE}/collections/:id`, ({ params }) => {
    const coll = mockAllCollections.find((c) => c.id === params.id && !c.deleted_at);
    if (!coll) {
      return HttpResponse.json({ detail: "Not found" }, { status: 404 });
    }
    coll.deleted_at = new Date().toISOString();
    return HttpResponse.json({ status: "deleted" });
  }),

  http.get(`${ADMIN_BASE}/tools/schemas`, () => {
    return HttpResponse.json({ schemas: mockToolSchemas });
  }),

  // =========================================================================
  // Portal API
  // =========================================================================

  http.get(`${PORTAL_BASE}/assets`, ({ request }) => {
    const url = new URL(request.url);
    const contentType = url.searchParams.get("content_type");
    const tag = url.searchParams.get("tag");
    const limit = parseInt(url.searchParams.get("limit") ?? "50", 10);
    const offset = parseInt(url.searchParams.get("offset") ?? "0", 10);

    let filtered = filterByMarks(portalAssets.filter((a) => !a.deleted_at), url);
    if (contentType) {
      filtered = filtered.filter((a) => a.content_type === contentType);
    }
    if (tag) {
      filtered = filtered.filter((a) =>
        a.tags.some((t: string) => t.toLowerCase().includes(tag.toLowerCase())),
      );
    }

    const page = filtered.slice(offset, offset + limit);

    // Build share summaries for the returned assets
    const share_summaries: Record<string, { has_user_share: boolean; has_public_link: boolean }> = {};
    for (const asset of page) {
      const shares = portalShares[asset.id];
      if (shares && shares.length > 0) {
        const active = shares.filter((s) => !s.revoked);
        share_summaries[asset.id] = {
          has_user_share: active.some((s) => !!s.shared_with_user_id),
          has_public_link: active.some((s) => !s.shared_with_user_id),
        };
      }
    }

    return HttpResponse.json({
      data: page.map(assetListRow),
      total: filtered.length,
      limit,
      offset,
      share_summaries,
    });
  }),

  http.post(`${PORTAL_BASE}/assets`, async ({ request }) => {
    const body = (await request.json()) as {
      name?: string;
      description?: string;
      content_type?: string;
      content?: string;
      tags?: string[];
    };
    if (!body.name?.trim()) {
      return HttpResponse.json({ detail: "name is required" }, { status: 400 });
    }
    if (!body.content_type?.trim()) {
      return HttpResponse.json({ detail: "content_type is required" }, { status: 400 });
    }
    if (!body.content) {
      return HttpResponse.json({ detail: "content is required" }, { status: 400 });
    }
    const id = `ast-${Date.now().toString(36)}`;
    const now = new Date().toISOString();
    const newAsset = {
      id,
      owner_id: "user-1",
      owner_email: "you@example.com",
      name: body.name.trim(),
      description: (body.description ?? "").trim(),
      content_type: body.content_type.trim(),
      s3_bucket: "mock-bucket",
      s3_key: `portal/user-1/${id}/content`,
      size_bytes: body.content.length,
      tags: body.tags ?? [],
      provenance: { tool_calls: [] },
      session_id: "",
      current_version: 1,
      thumbnail_version: 0,
      thumbnail_dark_version: 0,
      created_at: now,
      updated_at: now,
    };
    portalAssets.unshift(newAsset);
    return HttpResponse.json(newAsset, { status: 201 });
  }),
  // The platform prints an HTML asset in its renderer (#1983); the mock answers
  // with a stand-in PDF named after the asset, as the real route names it.
  http.get(`${PORTAL_BASE}/assets/:id/pdf`, ({ params }) => {
    const id = params.id as string;
    const asset = portalAssets.find((a) => a.id === id && !a.deleted_at);
    if (!asset) {
      return HttpResponse.json({ detail: "Not found" }, { status: 404 });
    }
    const name = asset.name.replace(/\.[^.]+$/, "") + ".pdf";
    return new HttpResponse("%PDF-1.7\n%mock\n", {
      headers: { "Content-Type": "application/pdf", "Content-Disposition": `inline; filename="${name}"` },
    });
  }),
  // Discarding an asset's tile is asking the platform's renderer to draw it
  // again (#1497, #1787). There is no renderer behind the mock, so it stands in
  // for one: the row reads as owed, then as drawn a moment later, which is the
  // sequence the Thumbnail panel shows a reader.
  http.delete(`${PORTAL_BASE}/assets/:id/thumbnail`, ({ params }) => {
    const asset = portalAssets.find((a) => a.id === params.id && !a.deleted_at);
    if (!asset) {
      return HttpResponse.json({ detail: "Not found" }, { status: 404 });
    }
    const drawn = { light: asset.thumbnail_s3_key, dark: asset.thumbnail_dark_s3_key };
    asset.thumbnail_s3_key = "";
    asset.thumbnail_dark_s3_key = "";
    asset.thumbnail_version = 0;
    asset.thumbnail_dark_version = 0;
    asset.thumbnail_failure = undefined;
    asset.thumbnail_failed_version = 0;
    setTimeout(() => {
      asset.thumbnail_s3_key = drawn.light || `thumbnails/${asset.id}.png`;
      asset.thumbnail_version = asset.current_version;
      if (drawn.dark) {
        asset.thumbnail_dark_s3_key = drawn.dark;
        asset.thumbnail_dark_version = asset.current_version;
      }
    }, MOCK_RENDER_MS);
    return HttpResponse.json({ status: "updated" });
  }),

  http.get(`${PORTAL_BASE}/assets/:id/thumbnail`, ({ params, request }) => {
    const id = params.id as string;
    const variant = new URL(request.url).searchParams.get("variant");
    const served = serveThumbnail(id, variant);
    if (served) return served;
    const asset = portalAssets.find((a) => a.id === id);
    if (asset?.content_type.includes("svg") && mockContent[id]) {
      return new HttpResponse(mockContent[id], { headers: { "Content-Type": "image/svg+xml" } });
    }
    // Every other one of the many made ones has a picture.
    return (/^gen-\d*[02468]$/.test(id) && serveThumbnail("ast-oneline", variant)) || new HttpResponse(null, { status: 404 });
  }),

  // The admin route answers the same variant parameter as the portal one: it is
  // where a collection's tiles come from when an administrator reads a
  // collection someone else owns (#1292), and that reader has a color mode too.
  http.get(`${ADMIN_BASE}/assets/:id/thumbnail`, ({ params, request }) => {
    const id = params.id as string;
    const variant = new URL(request.url).searchParams.get("variant");
    return serveThumbnail(id, variant) ?? new HttpResponse(null, { status: 404 });
  }),
  http.get(`${PORTAL_BASE}/assets/:assetId/shares`, ({ params }) => {
    const assetId = params.assetId as string;
    return HttpResponse.json(portalShares[assetId] ?? []);
  }),

  http.post(
    `${PORTAL_BASE}/assets/:assetId/shares`,
    async ({ params, request }) => {
      const assetId = params.assetId as string;
      const body = (await request.json()) as Record<string, unknown>;

      shareCounter++;
      const token = `tok_mock_${shareCounter}_${Math.random().toString(36).slice(2, 10)}`;

      const share: Share = {
        id: `shr-mock-${shareCounter}`,
        asset_id: assetId,
        token,
        created_by: "user-alice",
        shared_with_user_id: body.shared_with_user_id as string | undefined,
        shared_with_email: body.shared_with_email as string | undefined,
        shared_with_persona: body.shared_with_persona as string | undefined,
        permission: (body.permission as Share["permission"]) ?? "viewer",
        access_mode:
          (body.access_mode as Share["access_mode"]) ??
          (body.shared_with_user_id || body.shared_with_email || body.shared_with_persona ? "restricted" : "authenticated"),
        expires_at: body.expires_in
          ? new Date(
              Date.now() + parseDuration(body.expires_in as string),
            ).toISOString()
          : undefined,
        revoked: false,
        access_count: 0,
        created_at: new Date().toISOString(),
        hide_expiration: body.hide_expiration === true,
        notice_text: typeof body.notice_text === "string" ? body.notice_text : undefined,
      };

      if (!portalShares[assetId]) portalShares[assetId] = [];
      portalShares[assetId]!.push(share);

      return HttpResponse.json({
        share,
        share_url: `${window.location.origin}/portal/view/${token}`,
      });
    },
  ),

  // Who may share an asset (#2940).
  http.get(`${PORTAL_BASE}/assets/:assetId/sharing`, ({ params }) =>
    HttpResponse.json({ role: "owner", editors_share: editorsShare[params.assetId as string] ?? true, owner_email: "sarah.chen@example.com" }),
  ),
  http.put(`${PORTAL_BASE}/assets/:assetId/sharing`, async ({ params, request }) => {
    const on = ((await request.json()) as { editors_share: boolean }).editors_share;
    editorsShare[params.assetId as string] = on;
    return HttpResponse.json({ role: "owner", editors_share: on, owner_email: "sarah.chen@example.com" });
  }),

  // An asset's one general link (#2291): made, changed in place keeping its
  // token, or removed. The newest unaddressed, unposted link is the one.
  http.put(`${PORTAL_BASE}/assets/:assetId/link`, async ({ params, request }) => {
    const assetId = params.assetId as string;
    const body = (await request.json()) as {
      access_mode: Share["access_mode"];
      expires_in?: string;
      notice_text?: string;
      hide_expiration?: boolean;
    };
    const list = (portalShares[assetId] ??= []);
    const link = [...list]
      .reverse()
      .find((x) => !x.revoked && !x.shared_with_email && !x.shared_with_user_id && !x.shared_with_persona && !x.posted_to);
    const expiry = body.expires_in ? new Date(Date.now() + parseDuration(body.expires_in)).toISOString() : undefined;
    if (link) {
      link.access_mode = body.access_mode ?? link.access_mode;
      link.expires_at = link.access_mode === "public" ? (expiry ?? link.expires_at) : undefined;
      if (body.notice_text !== undefined) link.notice_text = body.notice_text;
      if (body.hide_expiration !== undefined) link.hide_expiration = body.hide_expiration;
      return HttpResponse.json({ share: link, share_url: `${window.location.origin}/portal/view/${link.token}` });
    }
    shareCounter++;
    const share: Share = {
      id: `shr-mock-${shareCounter}`,
      asset_id: assetId,
      token: `tok_mock_${shareCounter}`,
      created_by: "user-alice",
      permission: "viewer",
      access_mode: body.access_mode,
      expires_at: expiry,
      revoked: false,
      access_count: 0,
      created_at: new Date().toISOString(),
      hide_expiration: body.hide_expiration === true,
      notice_text: body.notice_text ?? "Proprietary & Confidential. Only share with authorized viewers.",
    };
    list.push(share);
    return HttpResponse.json({ share, share_url: `${window.location.origin}/portal/view/${share.token}` }, { status: 201 });
  }),

  http.delete(`${PORTAL_BASE}/assets/:assetId/link`, ({ params }) => {
    for (const s of portalShares[params.assetId as string] ?? []) {
      if (!s.shared_with_email && !s.shared_with_user_id && !s.shared_with_persona && !s.posted_to) s.revoked = true;
    }
    return new HttpResponse(null, { status: 204 });
  }),

  // A grant's permission, changed in place (#2291).
  http.patch(`${PORTAL_BASE}/shares/:id`, async ({ params, request }) => {
    const { permission } = (await request.json()) as { permission: Share["permission"] };
    for (const list of Object.values(portalShares)) {
      const share = list.find((s) => s.id === params.id);
      if (share) {
        share.permission = permission;
        return HttpResponse.json(share);
      }
    }
    return HttpResponse.json({ detail: "share not found" }, { status: 404 });
  }),

  http.delete(`${PORTAL_BASE}/shares/:id`, ({ params }) => {
    for (const list of Object.values(portalShares)) {
      const share = list.find((s) => s.id === params.id);
      if (share) {
        share.revoked = true;
        // The server answers 200 with its status (pkg/portal revokeShare).
        return HttpResponse.json({ status: "revoked" });
      }
    }
    return HttpResponse.json({ detail: "Not found" }, { status: 404 });
  }),
  // Who is behind an asset and whom it is shared with (#2531). The summary
  // carries no token or link address.
  http.get(`${PORTAL_BASE}/assets/:id/people`, ({ params }) => {
    const versions = versionsForAsset(params.id as string);
    const byWho = new Map<string, { email: string; versions: number; last_change: string }>();
    for (const v of versions) {
      if (!v.created_by || v.created_by === "sarah.chen@example.com") continue;
      const c = byWho.get(v.created_by) ?? { email: v.created_by, versions: 0, last_change: v.created_at };
      c.versions += 1;
      if (v.created_at > c.last_change) c.last_change = v.created_at;
      byWho.set(v.created_by, c);
    }
    return HttpResponse.json({
      owner: { email: "sarah.chen@example.com" },
      contributors: [...byWho.values()].sort((a, b) => b.last_change.localeCompare(a.last_change)),
    });
  }),
  http.get(`${PORTAL_BASE}/assets/:id/share-summary`, () =>
    HttpResponse.json({
      total: 4,
      personas: [{ persona: "finance", permission: "viewer" }],
      people: [
        { email: "j.martinez@example.com", permission: "editor" },
        { email: "alex.kim@example.com", permission: "viewer", expires_at: "2025-12-01T00:00:00Z" },
      ],
      links: [{ access_mode: "public", origin: "explicit", created_by: "sarah.chen@example.com", opened: 41 }],
    }),
  ),
  // Sign-off aggregation (#603).
  http.get(`${PORTAL_BASE}/assets/:id/signoff`, () => HttpResponse.json({ signed_off: 1, stakeholders: 3 })),
  http.get(`${PORTAL_BASE}/collections/:id/signoff`, () => HttpResponse.json({ signed_off: 2, stakeholders: 2 })),

  // Sharing with a persona (#2089): the personas the caller may name.
  http.get(`${PORTAL_BASE}/share-personas`, () =>
    HttpResponse.json({
      personas: [
        { name: "analyst", display_name: "Data Analyst", member_count: 14 },
        { name: "client-a", display_name: "Client A", external: true, member_count: 3 },
        { name: "data-engineer", display_name: "Data Engineer", member_count: 6 },
        { name: "inventory-analyst", display_name: "Inventory Analyst", member_count: 14 },
        { name: "store-manager", display_name: "Store Manager", member_count: 48 },
      ],
    }),
  ),

  http.get(`${PORTAL_BASE}/shared-with-me`, ({ request }) => {
    const url = new URL(request.url);
    const limit = parseInt(url.searchParams.get("limit") ?? "50", 10);
    const offset = parseInt(url.searchParams.get("offset") ?? "0", 10);

    const page = mockSharedWithMe.slice(offset, offset + limit);
    return HttpResponse.json({
      data: page,
      total: mockSharedWithMe.length,
      limit,
      offset,
    });
  }),

  // Activity, and everything it is made of.
  ...activityHandlers,

  // =========================================================================
  // Portal — Collections
  // =========================================================================

  http.get(`${PORTAL_BASE}/collections`, ({ request }) => {
    const url = new URL(request.url);
    const search = url.searchParams.get("search");
    const limit = parseInt(url.searchParams.get("limit") ?? "50", 10);
    const offset = parseInt(url.searchParams.get("offset") ?? "0", 10);

    let filtered = [...mockCollections];
    if (search) {
      const q = search.toLowerCase();
      filtered = filtered.filter(
        (c) =>
          c.name.toLowerCase().includes(q) ||
          c.description?.toLowerCase().includes(q),
      );
    }

    const page = filtered.slice(offset, offset + limit);
    return HttpResponse.json({
      data: page,
      total: filtered.length,
      limit,
      offset,
      share_summaries: {},
    });
  }),

  http.get(`${PORTAL_BASE}/collections/:id/thumbnail`, ({ params }) => {
    const id = params.id as string;
    const buffer = thumbnailStore.get(`col-${id}`);
    if (buffer) {
      return new HttpResponse(buffer, {
        headers: { "Content-Type": "image/png" },
      });
    }
    // A fixture that declares a thumbnail already has one, generated by its
    // owner before it was shared. Serve its first item's capture rather than
    // 404ing, or a collection nobody can sign in as shows a placeholder next
    // to collections that have mosaics.
    // Shared collections live in their own fixture list, not in
    // mockAllCollections, and a shared one is exactly the case this
    // fallback exists for.
    const coll =
      mockAllCollections.find((c) => c.id === id) ??
      mockSharedCollections.find((sc) => sc.collection.id === id)?.collection;
    if (coll?.thumbnail_s3_key) {
      // The first item whose asset RESOLVES, not simply the first item: a
      // collection can lead with an asset that has no capture, and serving
      // that 404 turns the card's placeholder into a broken image, which is
      // worse than the placeholder it replaced.
      for (const item of (coll.sections ?? []).flatMap((sec) => sec.items ?? [])) {
        const served = serveThumbnail(item.asset_id, null);
        if (served) return served;
      }
    }
    return new HttpResponse(null, { status: 404 });
  }),

  http.get(`${PORTAL_BASE}/collections/:id`, ({ params }) => {
    const col = collectionNamed(String(params.id));
    if (!col) {
      return HttpResponse.json({ detail: "Not found" }, { status: 404 });
    }
    const { mine, permission } = collectionFacts(col);
    return HttpResponse.json({ ...withItemAssetFields(col), is_owner: mine, can_edit: permission !== "viewer", can_manage: mine });
  }),

  // Add to collection from the asset viewer (#2260): the collections the
  // reader can edit, with the sections the asset is already in marked.
  http.get(`${PORTAL_BASE}/assets/:id/collection-targets`, ({ params, request }) => {
    const search = (new URL(request.url).searchParams.get("search") ?? "").toLowerCase();
    const data = mockCollections
      .filter((c) => !search || c.name.toLowerCase().includes(search))
      .map((c) => ({
        id: c.id,
        name: c.name,
        owner_email: c.owner_email,
        updated_at: c.updated_at,
        shared: false,
        sections: c.sections.map((s) => ({
          id: s.id,
          title: s.title,
          item_count: s.items.length,
          has_asset: s.items.some((i) => i.asset_id === params.id),
        })),
      }));
    return HttpResponse.json({ data });
  }),

  http.get(
    `${PORTAL_BASE}/collections/:collectionId/shares`,
    ({ params }) => {
      const collectionId = params.collectionId as string;
      // Populate the primary demo collection so the share dialog reads as
      // used (active link + one expired); other collections have none.
      if (collectionId !== "col-001") return HttpResponse.json([]);
      const shares: Share[] = [
        {
          id: "shr-col-001",
          asset_id: "col-001",
          token: "tok_col_1_h7k2m9q4",
          created_by: "user-alice",
          shared_with_email: "david.park@example.com",
          permission: "viewer",
          access_mode: "restricted",
          expires_at: new Date(Date.now() + 7 * 24 * 60 * 60 * 1000).toISOString(),
          revoked: false,
          access_count: 8,
          last_accessed_at: new Date(Date.now() - 3 * 60 * 60 * 1000).toISOString(),
          created_at: "2025-01-06T15:10:00Z",
        },
        {
          id: "shr-col-002",
          asset_id: "col-001",
          token: "tok_col_2_p3w8z1x6",
          created_by: "user-alice",
          permission: "viewer",
          access_mode: "public",
          revoked: false,
          access_count: 23,
          last_accessed_at: "2025-01-08T11:02:00Z",
          created_at: "2025-01-03T09:30:00Z",
        },
      ];
      return HttpResponse.json(shares);
    },
  ),

  http.post(
    `${PORTAL_BASE}/collections/:collectionId/shares`,
    async ({ params, request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      shareCounter++;
      const token = `tok_col_${shareCounter}_${Math.random().toString(36).slice(2, 10)}`;
      const share: Share = {
        id: `shr-col-${shareCounter}`,
        asset_id: params.collectionId as string,
        token,
        created_by: "user-alice",
        shared_with_user_id: body.shared_with_user_id as string | undefined,
        shared_with_email: body.shared_with_email as string | undefined,
        shared_with_persona: body.shared_with_persona as string | undefined,
        permission: (body.permission as Share["permission"]) ?? "viewer",
        access_mode:
          (body.access_mode as Share["access_mode"]) ??
          (body.shared_with_user_id || body.shared_with_email || body.shared_with_persona ? "restricted" : "authenticated"),
        expires_at: body.expires_in
          ? new Date(
              Date.now() + parseDuration(body.expires_in as string),
            ).toISOString()
          : undefined,
        revoked: false,
        access_count: 0,
        created_at: new Date().toISOString(),
        hide_expiration: body.hide_expiration === true,
        notice_text:
          typeof body.notice_text === "string" ? body.notice_text : undefined,
      };
      return HttpResponse.json({ share });
    },
  ),

  http.get(`${PORTAL_BASE}/shared-collections`, ({ request }) => {
    const url = new URL(request.url);
    const limit = parseInt(url.searchParams.get("limit") ?? "50", 10);
    const offset = parseInt(url.searchParams.get("offset") ?? "0", 10);

    const page = mockSharedCollections.slice(offset, offset + limit);
    return HttpResponse.json({
      data: page,
      total: mockSharedCollections.length,
      limit,
      offset,
    });
  }),

  ...fileListHandlers,
  ...fileHandlers,

  http.get("/api/v1/table-connections", () =>
    HttpResponse.json({ connections: mockTableConnections }),
  ),

  ...settingsHandlers,

  // =========================================================================
  // Admin — Keys
  // =========================================================================

  // =========================================================================
  // Portal: Share to a channel (#2241)
  // =========================================================================

  http.get(`${PORTAL_BASE}/channels`, () =>
    HttpResponse.json({
      channels: [
        {
          name: "team-chat", kind: "mattermost", mode: "immediate",
          description: "The team Mattermost",
          carries: "a title, a markdown body, files and a link",
          targets: [
            { id: "mm-town", name: "town-square" },
            { id: "mm-ops", name: "ops-alerts" },
          ],
        },
        // A second channel on the same bot, addressed to ops-alerts: it lists
        // the bot's chat channels too, and the picker offers each once (#2770).
        {
          name: "ops-alerts-mm", kind: "mattermost", mode: "immediate",
          description: "Operations alerts in Mattermost",
          carries: "a title, a markdown body, files and a link",
          target: "mm-ops",
          targets: [
            { id: "mm-town", name: "town-square" },
            { id: "mm-ops", name: "ops-alerts" },
          ],
        },
        {
          name: "ops-email", kind: "email", mode: "daily", description: "The operations mailing list",
          carries: "a subject, a rendered body, files and a link button, in the deployment's branded template",
          targets: [],
        },
      ],
    }),
  ),

  http.post(`${PORTAL_BASE}/assets/:id/channel-shares`, async ({ params, request }) => {
    const body = (await request.json()) as { channel: string; access_mode: string };
    return HttpResponse.json({
      channel: body.channel, kind: "mattermost", queued: 1, delivered: false,
      access: body.access_mode === "public" ? "public" : "signed_in",
      share_id: `share-post-${String(params.id)}`,
      detail: `accepted for delivery to "${body.channel}"; an administrator can see the outcome in the platform's notification history`,
    });
  }),

  // =========================================================================
  // Portal - Unified knowledge search (#661)
  // =========================================================================

  http.get(`${PORTAL_BASE}/search`, ({ request }) => {
    const url = new URL(request.url);
    const q = (url.searchParams.get("q") ?? "").trim();
    const sources = url.searchParams.getAll("sources");
    const attr = url.searchParams.getAll("attr");
    const work = findWork(attr);
    if (typeof work === "string") return HttpResponse.json({ detail: work }, { status: 400 });
    if (!q && attr.length === 0 && url.searchParams.getAll("entity_urns").length === 0) {
      return HttpResponse.json(
        { error: "q, attr or entity_urns is required" },
        { status: 400 },
      );
    }
    const groups = [
      {
        source: "catalog",
        hits: [
          {
            text: `daily_sales (matches "${q}")`,
            source: "catalog",
            ref: "mcp:dataset:(trino,acme-warehouse,analytics.public.daily_sales)",
            score: 0.94,
            entity_urns: ["mcp:dataset:(trino,acme-warehouse,analytics.public.daily_sales)"],
            dimension: "dataset",
          },
          {
            text: "customers",
            source: "catalog",
            ref: "mcp:dataset:(trino,acme-warehouse,analytics.public.customers)",
            score: 0.71,
            entity_urns: ["mcp:dataset:(trino,acme-warehouse,analytics.public.customers)"],
          },
        ],
      },
      {
        // Refs are real mock page ids (kp-seed-*) so "Open page" resolves.
        source: "knowledge_pages",
        hits: [
          {
            text: "Revenue Definition",
            source: "knowledge_pages",
            ref: "kp-seed-2",
            score: 0.88,
          },
          {
            text: "Fiscal Calendar",
            source: "knowledge_pages",
            ref: "kp-seed-1",
            score: 0.61,
          },
        ],
      },
      {
        source: "insights",
        hits: [
          {
            text: "Loyalty points are not recognized as revenue.",
            source: "insights",
            ref: "ins_loyalty_points",
            score: 0.78,
            status: "pending",
            entity_urns: [
              "mcp:dataset:(trino,acme-warehouse,analytics.public.daily_sales)",
            ],
          },
        ],
      },
      {
        source: "memory",
        hits: [
          {
            text: "The revenue column excludes returns.",
            source: "memory",
            ref: "mem_revenue_returns",
            score: 0.66,
            dimension: "business_knowledge",
          },
        ],
      },
      {
        // Real mock asset id so "Open asset" resolves.
        source: "assets",
        hits: [
          {
            text: "Q3 Revenue Dashboard",
            source: "assets",
            ref: "ast-001",
            score: 0.64,
          },
        ],
      },
      {
        // A real mock session id so "Open session" resolves. The caller's own
        // work is a search source (#1322): the session is found by what its
        // calls said they were for.
        source: "sessions",
        hits: [
          {
            text:
              "Sizing Q3 revenue by region for the board deck.\n" +
              "Saved: Q3 Revenue Dashboard\n6 calls on 2026-08-16",
            source: "sessions",
            ref: agentSessions[0]!,
            score: 0.62,
          },
        ],
      },
      {
        // Real mock prompt id so "Open prompt" resolves.
        source: "prompts",
        hits: [
          {
            text: "Churn cohort analysis",
            source: "prompts",
            ref: "prompt-001",
            score: 0.6,
          },
        ],
      },
    ];
    // With a filter, the other sources keep the items it found, and the
    // attributes source lists all of them (#3156).
    const held = attr.length ? [attributeHits(work)] : [];
    const worded = q ? groups.map((g) => ({ ...g, hits: attr.length ? g.hits.filter((h) => [...work.values()].some((w) => w.id === h.ref)) : g.hits })).filter((g) => g.hits.length > 0) : [];
    const answered = inServerOrder([...held, ...worded].filter((g) => g.hits.length > 0), q);
    const filtered = sources.length
      ? answered.filter((g) => sources.includes(g.source))
      : answered;
    // The catalog group stands in for a source the search ranked as deep as its
    // budget went and no further: its matched is a floor, and the coverage line
    // renders it "25+" rather than "25" (#1585).
    const coverage = filtered.map((g) => ({
      source: g.source,
      matched: g.source === "catalog" ? 25 : g.hits.length + 4,
      shown: g.hits.length,
      ...(g.source === "catalog" ? { matched_capped: true } : {}),
    }));
    const count = filtered.reduce((n, g) => n + g.hits.length, 0);
    return HttpResponse.json({ groups: filtered, coverage, count, ranking: "hybrid" });
  }),

  // Feature-area handler modules (issue #878). Spread last so any existing
  // handler above wins on an overlapping path; these only cover endpoints
  // that were previously unhandled (and rendered empty in demos/docs).
  ...apiCatalogHandlers,
  ...apiReferenceHandlers,
  ...promptHandlers,
  ...catalogKnowledgeHandlers,
  ...catalogHandlers,
  ...apiChangeHandlers,
  ...apiBrowseHandlers,
  ...sharedHandlers,
  ...changeHandlers,
  ...textHandlers,
  ...userHandlers,
  ...apiKeyHandlers,
  ...accessUserHandlers,
  ...peopleHandlers,
  // Automations, ahead of the older routes under /scripts and /handlers.
  ...automationHandlers,
  ...connectionEditorHandlers,
  ...connectionListHandlers,
  ...connectionPageHandlers,
  ...connectionSchemaHandlers,
  ...appdbHandlers,
  ...jobHandlers,
  ...appMoveHandlers,
  ...appPartHandlers,
  ...appDataHandlers,
  ...appHandlers,
  ...projectSecretHandlers,
  ...projectTimelineHandlers,
  ...projectTopicHandlers,
  ...chatHandlers,
  ...projectPlanHandlers,
  ...projectWorkHandlers,
  ...calendarHandlers,
  ...projectListHandlers,
  ...projectItemHandlers,
  ...projectPageHandlers,
  ...projectHandlers,
  ...attributeHandlers,
  ...attributeWorkHandlers,
  ...logHandlers,
  ...savedReportHandlers,
  ...projectHandlerHandlers,
  ...sitePageHandlers,
  ...approvalHandlers,
  ...homeHandlers,
  ...inboxHandlers,
  ...threadHandlers,
  ...sessionHandlers,
  ...callHandlers,
  ...assetRefHandlers,
  ...producerHandlers,
  ...oauthClientHandlers,
  ...secretHandlers,
  ...platformFeedbackHandlers,
  ...webhookEditorHandlers,
  ...webhookHandlers,
  ...ownSettingsHandlers,
  ...desktopHandlers,
  ...endpointHandlers,
  ...storageHandlers,
  ...catalogAdminHandlers,
  ...platformCatalogHandlers,
  ...definitionHandlers,
  // Status, Verified and links between assets (#2502, #2503, #2432).
  ...assetMarkHandlers({ assets: portalAssets, content: mockContent, permissions: sharedPermissions }),
  // The published version readers are served (#2510).
  ...publishedVersionHandlers({ assets: portalAssets, permissions: sharedPermissions }),
];
