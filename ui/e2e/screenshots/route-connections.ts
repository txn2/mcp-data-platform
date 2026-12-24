import { type ScreenshotRoute } from "./route-types";
import { appears } from "./helpers/appears";

// Every connection capture: the list, the editor, the two credential blocks
// whose fields only one auth mode has, the connection carrying both OAuth
// config vocabularies, the two states of a graphql connection's Schema card,
// and the create form. They live beside the manifest for the same reason the
// persona and script routes do -- one page's states kept together, and the
// manifest kept under its line budget.
export const adminConnectionRoutes: ScreenshotRoute[] = [
  {
    slug: "admin-connections",
    path: "/portal/admin/connections",
    category: "admin",
  },
  {
    // Connection editor (edit form). Select a connection, then open Edit.
    slug: "admin-connection-edit",
    path: "/portal/admin/connections",
    category: "admin",
    beforeCapture: async (page) => {
      const row = page.locator("text=acme-warehouse").first();
      if (await appears(row)) {
        await row.click();
        await page.waitForTimeout(400);
      }
      const edit = page.locator("button:has-text('Edit')").first();
      if (await appears(edit)) {
        await edit.click();
        await page.waitForTimeout(600);
      }
    },
  },
  {
    // The OAuth 2.1 credential block (#1681), captured on an api connection
    // stored in the canonical shape: auth_mode "oauth" with the grant in its
    // own field. The editor read only the earlier oauth2_* spelling, so this
    // connection opened with no auth configuration at all.
    slug: "admin-connection-oauth",
    path: "/portal/admin/connections?kind=api&name=acme-billing-api",
    category: "admin",
    beforeCapture: async (page) => {
      const edit = page.locator("button:has-text('Edit')").first();
      if (await appears(edit)) {
        await edit.click();
        await page.waitForTimeout(600);
      }
      // The block is taller than the frame, so the capture is anchored where
      // it reads as one form: the grant picker down to the endpoint auth style.
      const style = page.locator("text=Endpoint auth style").first();
      if (await appears(style)) {
        await style.scrollIntoViewIfNeeded();
        await page.waitForTimeout(300);
      }
    },
  },
  {
    // The token lifetime field (#2236) under the OAuth block of an api
    // connection whose token endpoint states no expiry.
    slug: "admin-connection-token-lifetime",
    path: "/portal/admin/connections?kind=api&name=acme-billing-api",
    category: "admin",
    beforeCapture: async (page) => {
      const edit = page.locator("button:has-text('Edit')").first();
      if (await appears(edit)) {
        await edit.click();
        await page.waitForTimeout(600);
      }
      const lifetime = page.locator("text=Token lifetime").first();
      if (await appears(lifetime)) {
        await lifetime.scrollIntoViewIfNeeded();
        await page.waitForTimeout(300);
      }
    },
  },
  {
    // A connection carrying both OAuth config vocabularies (#1682). The values
    // nothing reads are struck through and badged rather than listed beside the
    // live ones as equals, which is the state an operator has to be able to see.
    slug: "admin-connection-oauth-shadowed",
    path: "/portal/admin/connections?kind=api&name=acme-analytics-api",
    category: "admin",
    beforeCapture: async (page) => {
      // Anchored on the configuration table, where the struck-through values
      // are: the status card's warning sits just above it.
      const shadowed = page
        .locator("text=OAuth Client ID (legacy key)")
        .first();
      if (await appears(shadowed)) {
        await shadowed.scrollIntoViewIfNeeded();
        await page.waitForTimeout(300);
      }
    },
  },
  {
    // The signed_jwt credential block (#1648), captured on the connection whose
    // upstream needs it: the algorithm picker and the claims the upstream
    // registered, which no other auth mode has.
    slug: "admin-connection-signed-jwt",
    // The panel reads its selection from the query string, which selects the
    // connection without depending on where its row lands in the sidebar.
    path: "/portal/admin/connections?kind=api&name=acme-erp-api",
    category: "admin",
    beforeCapture: async (page) => {
      const edit = page.locator("button:has-text('Edit')").first();
      if (await appears(edit)) {
        await edit.click();
        await page.waitForTimeout(600);
      }
      // The credential block is taller than the frame, so the capture is
      // anchored where it reads as one form: the algorithm picker and the key
      // material at the top, down to the two timings.
      const issuer = page.locator("text=Issuer (iss)").first();
      if (await appears(issuer)) {
        await issuer.scrollIntoViewIfNeeded();
        await page.waitForTimeout(300);
      }
    },
  },
  {
    // The OAuth block on the jwt_bearer grant (#1734): the grant picker, the
    // token endpoint and optional client credential, and the signed-assertion
    // fields the grant adds.
    slug: "admin-connection-jwt-bearer",
    path: "/portal/admin/connections?kind=api&name=acme-ledger-api",
    category: "admin",
    beforeCapture: async (page) => {
      const edit = page.locator("button:has-text('Edit')").first();
      if (await appears(edit)) {
        await edit.click();
        await page.waitForTimeout(600);
      }
      // The grant picker is already in the first frame, so it is placed at
      // the top rather than merely brought into view: what the capture is
      // for is the signed-assertion block beneath it.
      const grant = page.locator("text=Grant type").first();
      if (await appears(grant)) {
        await grant.evaluate((el) => el.scrollIntoView({ block: "start" }));
        await page.waitForTimeout(300);
      }
    },
  },
  {
    // The Schema card on a graphql connection that holds a schema whose last
    // re-read the endpoint refused (#1689). The card renders the held schema
    // -- operation count, source, read time, hash -- with the refusal beside
    // it; it used to render this state as "the platform holds no schema", and
    // an operator reading that re-uploads a schema the platform already has.
    slug: "admin-connection-graphql-schema",
    path: "/portal/admin/connections?kind=graphql&name=acme-orders-graphql",
    category: "admin",
    beforeCapture: async (page) => {
      const card = page.locator("text=operations").first();
      if (await appears(card)) {
        await card.scrollIntoViewIfNeeded();
        await page.waitForTimeout(300);
      }
    },
  },
  {
    // The other Schema card state: the platform holds no schema at all, which
    // is the only state that says so.
    slug: "admin-connection-graphql-no-schema",
    path: "/portal/admin/connections?kind=graphql&name=acme-partners-graphql",
    category: "admin",
    beforeCapture: async (page) => {
      const card = page.locator("text=holds no schema").first();
      if (await appears(card)) {
        await card.scrollIntoViewIfNeeded();
        await page.waitForTimeout(300);
      }
    },
  },
  {
    // Connection create form (new gateway/Trino/S3 connection).
    slug: "admin-connection-create",
    path: "/portal/admin/connections",
    category: "admin",
    beforeCapture: async (page) => {
      const add = page.locator("button:has-text('Add Connection')").first();
      if (await appears(add)) {
        await add.click();
        await page.waitForTimeout(600);
      }
    },
  },
  {
    // A connection whose secret has no value yet (#3199).
    slug: "admin-connection-waiting",
    path: "/portal/admin/connections?kind=api&name=acme-shipping",
    category: "admin",
  },
];
