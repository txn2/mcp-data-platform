# Documents that fit any screen

A document you save is opened on whatever screen the reader has. A share link
is followed on a phone as readily as on a laptop, and the reader who gets the
narrow one cannot widen it. So the width of the reader's screen is the width
you have, and the only correct behaviour is for the document to reflow into it.

The failure this prevents is specific: the page scrolls sideways. A reader then
pans left and right to read a sentence, a heading is cut off mid-word, and
whatever you put on the right of a row -- a total, a legend, a control -- is
off the screen with nothing to say it is there.

## Who owns the frame

What you write is wrapped differently per content type, and the difference
decides what you are responsible for.

```mermaid
flowchart TD
  A["What you save"] --> H{"content_type"}
  H -- "text/html" --> HF["your own document,<br/>shown in a full-width frame"]
  H -- "text/jsx" --> JF["your component, in a document<br/>the platform writes"]
  H -- "image/svg+xml" --> SF["your markup, placed<br/>inline in the page"]
  H -- "text/markdown, text/csv,<br/>application/json" --> MF["the platform's renderer<br/>owns the layout"]
  HF --> HR["you declare the viewport,<br/>the reset and every style"]
  JF --> JR["the platform declares the viewport<br/>and a 16px body padding;<br/>you style the component"]
  SF --> SR["it is placed at the size<br/>its own attributes give it"]
  MF --> MR["nothing to do:<br/>it already reflows"]
```

An `html` asset is a whole document of yours, shown in a frame exactly as wide
as the reader's page area. Nothing above it can correct a layout that does not
fit.

A `jsx` asset is a component. The platform writes the surrounding document, and
with it the viewport declaration, a `box-sizing: border-box` reset and 16px of
body padding, and it resolves `react`, `react-dom`, `recharts` and
`lucide-react` for you. There is no CSS framework in that document: the styles
are yours, inline or in a `<style>` you render.

An `svg` asset is inlined into the page rather than framed, so it occupies
exactly the size its own attributes ask for.

`markdown`, `csv`, `json` and the other text families are drawn by the
platform's own renderers, which already reflow. Write those without thinking
about width at all.

## The rules

**No page-holding element gets a width in pixels.** `max-width` is the
constraint to reach for, and a percentage, `rem` or `ch` is the unit. A
`width: 1200px` container, or any `min-width` wider than about 320px, is wider
than a phone and cannot shrink. Where a fixed measure genuinely belongs (an
icon, a rule, a badge), it is small enough not to hold the page open.

**An `html` document declares the viewport.** Without it a phone browser lays
the document out at a notional desktop width and then scales the whole thing
down, so the type is unreadable even though nothing overflows:

```html
<meta name="viewport" content="width=device-width, initial-scale=1">
```

The platform writes this line for a `jsx` asset. For an `html` asset it is
yours, and it is the single most common thing missing from one.

**Rows wrap or stack.** A header with a title and controls, a strip of stat
tiles, a two-column body: each is a row that must become a column on a narrow
screen. Two rules do it, and one of them is always enough:

```css
.row  { display: flex; flex-wrap: wrap; gap: 1rem; }
.grid { display: grid; gap: 1rem; grid-template-columns: repeat(auto-fit, minmax(min(16rem, 100%), 1fr)); }
```

`auto-fit` with a `minmax` floor is the one to prefer for tiles and cards: it
chooses the column count from the space available instead of naming a
breakpoint, so it is right at every width rather than at the two you thought
of. Wrap the floor in `min(..., 100%)`: a bare `minmax(20rem, 1fr)` is a
320-pixel column that cannot shrink, and with the body's padding it is wider
than a phone. A fixed count (`repeat(4, 1fr)`) is four columns on every screen;
give it a breakpoint or use `auto-fit`.

**A flex or grid child that holds long content gets `min-width: 0`.** Its
default minimum width is the width of its content, so a child holding a long
heading, a code line or a chart refuses to shrink and pushes the row past the
screen even though the row wraps.

**Only a table, a code block or a diagram may be wider than the screen, and
each goes in its own scroll box.** The body itself never scrolls sideways; a
wide table scrolls inside its own container while the page around it stays put.

```html
<div style="overflow-x: auto; max-width: 100%"><table>...</table></div>
```

Prefer not needing it. A table of twelve columns is unreadable on a phone
whether it scrolls or not; pick the four columns that carry the answer and put
the rest in a second view or leave them out.

**Images and SVGs are capped at the container.** `max-width: 100%` with
`height: auto` on every `<img>`. An inline `<svg>` is placed at the size its
own attributes give it, so give it a `viewBox` and let the width come from the
page:

```html
<svg viewBox="0 0 800 400" width="100%" height="auto" role="img" aria-label="Revenue by month">
```

A `width="800" height="400"` with no `viewBox` is 800 pixels wide on a 400
pixel screen, every time.

**Type and spacing in relative units.** `rem` for both, and `clamp()` where a
heading should shrink with the page: `font-size: clamp(1.25rem, 4vw, 2rem)`. A
40px gutter is a tenth of a phone screen.

**A chart sizes to its container, and the container has a height.** In a `jsx`
document, wrap a recharts chart in `ResponsiveContainer` and give the element
around it a real height, because a percentage height inside an auto-height
parent resolves to zero and the chart does not draw at all:

```jsx
<div style={{ width: "100%", height: 320 }}>
  <ResponsiveContainer>
    <LineChart data={rows}>...</LineChart>
  </ResponsiveContainer>
</div>
```

**Never `100vw` for a width.** `width: 100vw` is the window including its
scrollbar, so it is always a little wider than the page and scrolls it
sideways. `width: 100%` is the page. The same holds for a chart library's
fixed width: `<LineChart width={800}>` or `chart.resize(800, 400)` is 800
pixels on every screen; size it from its container.

**Nothing positioned past the edge.** An absolutely positioned badge, tooltip
or decoration placed with a positive `right` offset larger than its container,
or a negative margin, extends the page as surely as a wide box does.

**Long unbroken strings get a break rule.** A URN, a file path, a hash or a SQL
string in a heading will hold a column open past the screen on its own.
`overflow-wrap: anywhere` on the element that holds it, or `word-break:
break-all` for an identifier, is the fix.

## What saved documents miss most

Dashboards and reports agents have saved break on a phone in the same three
ways, each of them a rule above:

- **No viewport declaration.** An `html` document without the `<meta
  name="viewport">` line is drawn at a desktop width and shrunk, so a layout
  that would have reflowed never gets the chance.
- **A breakpoint for a tablet and none for a phone.** A strip of KPI tiles
  written `repeat(6, 1fr)` with one `@media (max-width: 900px)` that drops it
  to `repeat(3, 1fr)` is still three columns of 100-pixel tiles at 375 pixels,
  each figure cut off. `repeat(auto-fit, minmax(min(10rem, 100%), 1fr))`
  needs no breakpoint at all.
- **A card floor wider than the room left.** `minmax(300px, 1fr)` inside a
  page with 24 pixels of padding a side leaves 327 pixels of a 375-pixel
  screen: one card, and anything wider in it pushes past the edge.

## Before you save

Read back what you have written and look for the things that break it:

1. a `width` or `min-width` in pixels on anything that holds the page, or a
   `100vw`,
2. an `html` document with no viewport declaration,
3. a `display: flex` row with no `flex-wrap`, or a flex child holding long
   content with no `min-width: 0`,
4. a grid with a fixed column count, or a `minmax` floor not wrapped in
   `min(..., 100%)`,
5. a `<table>` or `<pre>` that is not inside a scroll container,
6. an `<svg>` or `<img>` with fixed pixel dimensions and no `max-width`, or a
   chart given a pixel width instead of its container's.

Each of them is one line to fix while you are still composing, and each of them
is a document the reader has to pan across once it is saved. Then picture the
document 375 pixels wide, the width of a common phone: every row a column,
every table in its box, every chart as wide as the screen. The asset's page in
the portal at that width is the check.

Links work as written. In an HTML, JSX or Markdown document, a link to a
website (`http:` or `https:`) or an email address (`mailto:`) opens in a new
tab when the reader clicks it, and the page they were reading stays put; in
HTML and JSX so does a link with `target="_blank"` and a `window.open` from a
click. An in-page `#anchor` scrolls within the document. Any other scheme
(`javascript:`, `data:`, `tel:`) opens nothing, and nothing opens without the
reader's click, so a link is never a substitute for showing the thing itself.

A video in a document plays only from a host on the deployment's embed hosts
list or from an uploaded clip; mcp:knowledge_page:platform-visual-libraries
says which. A document that references a logo or a data file rather than
embedding it is covered by
mcp:knowledge_page:platform-asset-references-and-the-refresh-loop,
and which media type to declare for what you wrote by
mcp:knowledge_page:platform-content-types-for-stored-files.
