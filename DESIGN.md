---
name: Tabularia
description: Self-hosted visual data preparation; a dense, themed workbench where the data is the subject and the interface recedes.
colors:
  # Default theme (dark, no data-theme attribute). Keys are the real custom-property
  # names in frontend/assets/main.css. Light / dracula / monokai / imperium values: see Colors.
  accent: "#4f8cff"
  accent-hi: "#7aa8ff"
  grad-accent-end: "#7c6cff"
  on-accent: "#ffffff"
  accent-2: "#6ee7b7"
  on-accent-2: "#0f1117"
  violet: "#a78bfa"
  danger: "#ff6b6b"
  bg: "#0b0e14"
  bg-soft: "#0f131c"
  panel: "#141926"
  panel-2: "#1b2130"
  border: "#262e40"
  border-soft: "#1e2534"
  control-border: "#5c6884"
  edge: "#3d4a66"
  text: "#e8ebf2"
  muted: "#8b93a7"
  # Operation-category encoding (composables/useOpIcons.ts and components/nodes).
  # Literal values, identical in every theme.
  op-columns: "#4f8cff"
  op-rows: "#f59e0b"
  op-nulls: "#a78bfa"
  # the null-handling category as ink on a header (the null bar, «33% ∅»): op-nulls, or
  # #7c3aed on the light and imperium themes, 3:1 at least on panel-2
  op-nulls-ink: "#a78bfa"
  op-shape: "#6ee7b7"
  op-foreach: "#f472b6"
  op-output: "#fbbf24"
  op-control: "#38bdf8"
  edge-sequence: "#c084fc"
typography:
  headline:
    fontFamily: "'IBM Plex Sans', system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "19px"
    fontWeight: 700
  title:
    fontFamily: "'IBM Plex Sans', system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "16px"
    fontWeight: 700
  body:
    fontFamily: "'IBM Plex Sans', system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "13.5px"
    fontWeight: 400
  body-dense:
    fontFamily: "'IBM Plex Sans', system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "12px"
    fontWeight: 400
  label:
    fontFamily: "'IBM Plex Sans', system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "12px"
    fontWeight: 500
  label-caps:
    fontFamily: "'IBM Plex Sans', system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
    fontSize: "11.5px"
    fontWeight: 600
    letterSpacing: "0.05em"
  mono:
    fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace"
    fontSize: "12px"
    fontWeight: 400
rounded:
  xs: "4px"
  sm: "6px"
  md: "8px"
  lg: "10px"
  xl: "14px"
  pill: "999px"
spacing:
  control-gap: "6px"
  stack: "8px"
  section: "16px"
  page-y: "22px"
  page-x: "24px"
components:
  button:
    backgroundColor: "{colors.panel-2}"
    textColor: "{colors.text}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
    padding: "6px 12px"
  button-primary:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.on-accent}"
    rounded: "{rounded.md}"
    padding: "6px 12px"
  button-mini:
    backgroundColor: "{colors.panel-2}"
    textColor: "{colors.text}"
    rounded: "{rounded.md}"
    padding: "3px 8px"
    height: "24px"
  button-danger:
    backgroundColor: "{colors.panel-2}"
    textColor: "{colors.danger}"
    rounded: "{rounded.md}"
    padding: "6px 12px"
  button-danger-hover:
    backgroundColor: "{colors.danger}"
    textColor: "#ffffff"
  input:
    backgroundColor: "{colors.bg-soft}"
    textColor: "{colors.text}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
    padding: "6px 10px"
  select-trigger:
    backgroundColor: "{colors.bg-soft}"
    textColor: "{colors.text}"
    rounded: "{rounded.md}"
    padding: "6px 10px"
  select-panel:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.text}"
    rounded: "{rounded.lg}"
    padding: "4px"
  nav-link:
    textColor: "{colors.muted}"
    typography: "{typography.label}"
    padding: "0 13px"
    height: "52px"
  nav-link-active:
    textColor: "{colors.text}"
  tag:
    backgroundColor: "{colors.panel-2}"
    textColor: "{colors.muted}"
    rounded: "{rounded.md}"
    padding: "1px 7px"
  list-table:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.text}"
    rounded: "{rounded.lg}"
  list-table-header:
    backgroundColor: "{colors.panel-2}"
    textColor: "{colors.muted}"
    typography: "{typography.label-caps}"
    padding: "9px 14px"
  data-table-header:
    backgroundColor: "{colors.panel-2}"
    textColor: "{colors.accent-hi}"
    padding: "5px 9px"
  dialog-card:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.text}"
    rounded: "{rounded.xl}"
    padding: "18px 20px"
  toast:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.text}"
    rounded: "{rounded.lg}"
    padding: "10px 12px"
  flow-node:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.text}"
    rounded: "{rounded.lg}"
  skeleton:
    backgroundColor: "{colors.panel-2}"
    rounded: "{rounded.xs}"
    height: "12px"
---

# Design System: Tabularia

## Overview

**Creative North Star: "The Quiet Instrument"**

Tabularia is a working tool that people keep open all day: a flow canvas, preview grids, run histories, catalogs. The interface is built like an instrument housing around the data. Surfaces are a stack of close, cool neutrals; chrome is small, sentence-case and low-contrast against itself; the only saturated things on a screen are the primary action, the operation-category colour of a node, and the state of a run. The product principle "the data is the subject; the interface recedes" is visible in the build as density (13.5px body, 12px data cells, 52px top bar, 6px control padding) rather than as emptiness.

The whole palette lives in CSS custom properties on `:root` and is swapped by a single `data-theme` attribute on `<html>`: dark (default, midnight blue), light (cool greys, not pure white pages), dracula and monokai (the editor palettes this audience already lives in), and imperium (the colours of Rome in a modern key: travertine and marble surfaces, ink text, Tyrian purple for the action, gold as a detail, Pompeian red, laurel). Components never know which theme is active; they name roles. Charts and the sign-in canvas, which cannot read CSS variables, resolve the same tokens at runtime and re-resolve when the theme changes.

Motion is functional and brief (0.1 to 0.22s state transitions, a skeleton shimmer, a dashed flow on the data edges the engine is working along). A data edge has two moving states, never both: while the engine works along it, a fast dashed flow (`animated`, wins over everything); at rest, when its source node's result is in the step cache (`edge-cached`), small round dots in `--cache-ring` travel slowly from source to target for four turns (about six seconds) and then stand still as a dotted link: a quiet «data passes» that plays when the editor opens, when a step's result lands in the cache, when the engine stops working along the edge and when the pointer leaves it. It is gone on selected, hovered and drop-target edges and on sequence edges, and does not travel under reduced motion. It never runs without end: a stroke animated forever keeps a processor core busy with the editor at rest. There is exactly one authored motion moment in the product: the ordering field behind the sign-in card, where scattered, dirty numeric values settle into a right-aligned table. It is the product's purpose drawn in its own material (monospace numbers, table rules, theme tokens) and it is not a pattern to repeat elsewhere.

**Key Characteristics:**
- Five themes from one role vocabulary; dark is the default, selection persisted per browser.
- Dense by intent: 13.5px base, 12px data, controls at 6px vertical padding; density relaxes only under `pointer: coarse`.
- Tonal layering first (bg, bg-soft, panel, panel-2), 1px borders second, two shadow steps third.
- One gradient, reserved for the primary action.
- Colour as encoding: operation categories, run outcomes, engines. Never as decoration.
- IBM Plex Sans for the interface, the system monospace for anything that is data, code or an identifier.
- lucide icons at 11 to 18px, always beside a label or carrying an `aria-label`.
- Every visible string goes through i18n (five locales, English base).

## Colors

A cool, low-chroma neutral stack carrying one blue accent, one green for positive outcomes, one violet for a third category, and one red for danger; each theme re-values the same roles.

### Primary
- **Signal Blue** (`accent`): hover and focus borders, the active nav underline, selected rows and edges, links on hover, handles on the canvas, the default node accent.
- **Signal Blue, raised** (`accent-hi`): text that must read as accent on a panel: data-grid column headers, the active option in a Select.
- **Accent Gradient** (`--grad-accent`, 135deg from `accent` to `grad-accent-end`): the fill of `button.primary` and `.btn-link` only.
- **On Accent** (`on-accent`): text on the gradient. White on dark, light and imperium; dark on dracula and monokai, where the gradient is light.
- **Accent Tint** (`--tint-accent`, accent at 10 to 16% alpha): the fill of active tabs, active theme chips, role badges.

### Secondary
- **Outcome Green** (`accent-2`): success messages, OK status lines, the source-node accent, success toasts. `on-accent-2` is the text colour when green is used as a fill (light theme flips it to white).

### Tertiary
- **Violet** (`violet`): a third category where blue and green are taken (executions and refreshes in charts, null-handling operations).
- **Danger Red** (`danger`): error text, destructive buttons (outlined at rest, filled on hover), error toasts.

### Neutral
- **Page** (`bg`): the app background and the canvas.
- **Well** (`bg-soft`): the inside of inputs and Select triggers.
- **Panel** (`panel`): every raised surface: sidebars, tables, dialogs, menus, toasts, nodes.
- **Panel, second step** (`panel-2`): default buttons, table headers, row hover in list tables, tags, skeleton blocks.
- **Border** (`border`) and **Soft Border** (`border-soft`): panel outlines and header rules; cell rules and the 1px gaps of the editor grid.
- **Control Border** (`control-border`): the outline of anything you type or pick in. Separate from `border` on purpose: a field's fill differs from its panel by about 1.06:1, so the outline is what says "write here" and it holds 3:1 (WCAG 1.4.11) in every theme.
- **Text** (`text`) and **Muted** (`muted`): primary copy; labels, hints, table headers, inactive nav, placeholder.
- **Edge** (`edge`): data edges on the canvas at rest.
- Derived, theme-dependent alphas: `--scrim` (behind modals), `--topbar-bg` (88 to 92% panel, under an 8px blur), `--row-even` and `--row-hover` (data-grid zebra and hover), `--sheen` (node title highlight), `--shimmer` (skeleton sweep).

### Brand roles (the mark)
The mark ("order from noise", `brand/BRAND.md`) adds no tokens; its three parts name existing roles. **Order**, the grid, is `text`; **Noise**, the loose fragments before the flow, is `muted`; **Flow**, the curve, is `accent`. In the default dark theme these are exactly the brand values (Order `#e8ebf2`, Noise `#8b93a7`, Flow `#4f8cff`, Ink `#0b0e14` = `bg`), and the brand's secondary **Trusted** mint `#6ee7b7` is `accent-2`, which keeps its role here (an outcome that passed), not a decorative one. Other themes re-value the roles and the mark follows them.

### Theme values

| role | dark (default) | light | dracula | monokai | imperium |
|---|---|---|---|---|---|
| bg | #0b0e14 | #f4f6fb | #1e1f29 | #1e1f1c | #f2ece3 |
| bg-soft | #0f131c | #ffffff | #21222c | #242520 | #fdfbf7 |
| panel | #141926 | #ffffff | #282a36 | #272822 | #fbf8f3 |
| panel-2 | #1b2130 | #eef1f7 | #343746 | #33342b | #efe7dc |
| border | #262e40 | #d7dde9 | #44475a | #49483e | #ddd1c2 |
| border-soft | #1e2534 | #e6eaf2 | #343746 | #33342b | #e9e0d4 |
| control-border | #5c6884 | #7c8699 | #737898 | #7b7867 | #8a7b70 |
| text | #e8ebf2 | #1b2233 | #f8f8f2 | #f8f8f2 | #2a1c21 |
| muted | #8b93a7 | #5f6b81 | #9ca5d0 | #a6a28c | #6b5c56 |
| accent | #4f8cff | #3b6fe0 | #bd93f9 | #66d9ef | #8a1c4a |
| accent-hi | #7aa8ff | #2b57c4 | #d3b6fb | #8ee6f5 | #6c1539 |
| grad-accent end | #7c6cff | #6a5cff | #ff79c6 | #a6e22e | #6e1a40 |
| on-accent | #fff | #fff | #21222c | #1e1f1c | #fff |
| accent-2 | #6ee7b7 | #0a7d56 | #50fa7b | #a6e22e | #4a6a26 |
| on-accent-2 | #0f1117 | #ffffff | #0f1117 | #0f1117 | #ffffff |
| violet | #a78bfa | #7c3aed | #ff79c6 | #ae81ff | #7a5a0e |
| danger | #ff6b6b | #e02424 | #ff5555 | #fb4a8b | #b5321e |
| edge | #3d4a66 | #b3bdd0 | #6272a4 | #75715e | #c2b2a3 |

Imperium is not an existing palette but an authored one, and a light one: travertine for the page, marble for panels, ink with a porphyry hint for text; Tyrian purple, the red-violet of the senatorial stripe and the imperial cloak, for the accent and the primary gradient (lit wine to deep wine, white text); gold, darkened to read on marble, as the third colour; Pompeian red for danger, laurel for success, burnt ochre for warning. The purple leans violet (hue 335°) and the danger red leans orange (8°), so a primary button never reads as an error, and the ochre is kept away from the gold. No textures and no "Roman" capitals: the character is in the colours, the forms stay the app's. Every value is measured in a comment beside it in `main.css`.

Several theme values were moved off the "official" palette to reach AA (light `accent-2`, dracula `muted`, monokai `danger`); the reasons are in comments beside each value in `main.css`. Keep that habit: a theme colour that fails contrast is changed, with the measurement written next to it.

The browser's own surfaces follow the theme: text selection is the accent at 34% and native checkboxes and radios take `accent-color: var(--accent)`. The two heatmaps (run calendar, schedule load) scale `accent-2` and `accent` with alpha, read at runtime like the other charts, so they change with the theme instead of keeping the default blue and green.

### Finishes

A finish is a material laid over the theme: the theme gives the colours, the finish the texture and the sheen. It is the person's choice, under the theme in the settings menu, with a slider for how strong the reflections are; none is on by default, and without one the app is the flat app described here. Three exist (`assets/finishes.css`, `composables/useFinish.ts`): glass (translucent bars over soft patches of the theme's colours), honeycomb (a very fine hexagonal mesh, tone on tone, under a diagonal reflection) and neo-brutal (a shape as well as a material: square corners, borders in the ink colour, hard offset shadows, buttons that go down when pressed, bars and active items in one solid block of the theme's colour, whose saturation is the slider).

- On `<html>`: `data-finish` (absent for none) and `--finish-sheen`, a number from 0 to 1. Every rule of the stylesheet hangs on `:root[data-finish…]`.
- **Drifting reflections** (`data-finish-drift` on `<html>`, a switch under the sheen in the settings menu, off by default and kept in `localStorage`). The reflection a finish lays on the page wanders: a round in two minutes, some tens of pixels at the corners, so nobody sees it move. It is there with glass and honeycomb; neo-brutal has no reflection, and the switch is not shown. It leaves the page's fixed layer for one of its own (`body::before`, 8% larger than the window on every side), and only that layer's `transform` changes, in steps of three tenths of a second: the layer is placed again, not painted again (a bar with a backdrop blur, as the glass finish's, blurs it again at each step), and the screen is redrawn about three times a second, not sixty. Never on the bars, the headings or the boxes. Not with `prefers-reduced-motion: reduce` nor with `prefers-contrast: more`, where the switch is not offered either. It is the one ambient motion of the working app, and it is the person's choice.
- A finish is written from the theme's own tokens, so it follows the five themes with no palette of its own.
- The material is for bars, the page behind the content, the headers of panels and widgets, side navigations and tab strips. **Never for data**: tables, grids, the flow canvas, charts, code editors and fields keep a plain ground.
- The reflections are tinted by the theme's accent colours and scale with the slider, up to values where secondary text on a bar falls under 4.5:1: that is the person's call, made with the slider. With `prefers-contrast: more` or forced colours the material is not drawn at all.
- A header or bar whose class is too generic to select safely carries `data-fin="bar"`, `"head"` or `"tabs"`; a box of its own whose class a finish could not name (Explore's sheet) carries `data-fin="box"`, and takes the shape a finish gives to boxes.
- The stylesheet gives no ground to data. A table or a list of rows is never laid straight on the page: it lives in a box with a ground of its own (a card, a list table, Explore's sheet), so no finish has texture behind data and none has to back a table with a slab.

### Operation-category encoding
Nodes, sidebar entries and lineage use a fixed category colour as a 3px left edge plus icon tint: column operations `op-columns`, row operations `op-rows`, null handling `op-nulls`, reshape and combine (and sources) `op-shape`, foreach `op-foreach`, outputs and sinks `op-output`, control nodes and S3 `op-control`. Sequence (orchestration) edges are `edge-sequence`, dashed and static, to separate them from animated data edges. The map lives in one place, `composables/useOpIcons.ts`.

### Named Rules
**The Role, Not Hex Rule.** Component CSS names a role (`var(--panel-2)`), never a value. A colour that must sit on the accent uses `--on-accent`, never `#fff`: on two of five themes the accent is light.

**The Control Border Rule.** Anything the user types or picks in is outlined with `--control-border`; separators, tables and cards use `--border`. The two are never interchanged.

**The One Gradient Rule.** `--grad-accent` fills the primary action of a view and nothing else. No gradient text, no gradient panels.

**The Colour Is Encoding Rule.** Saturated colour outside the accent means something: an operation category, a run outcome, an engine. If it encodes nothing, it is a neutral.

## Typography

**Display / Body Font:** IBM Plex Sans, self-hosted variable woff2 (`frontend/assets/fonts/ibm-plex-sans-latin-var.woff2`, weights 100 to 700, latin subset, `font-display: swap`, no CDN), falling back to `system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif`.
**Label/Mono Font:** the system monospace stack (`ui-monospace, SFMono-Regular, Menlo, monospace`). No mono webfont is shipped.

**Character:** One technical sans at small sizes, chosen because it is narrower than the geometric face it replaced and keeps tables compact. Hierarchy comes from weight and from `muted` versus `text`, not from size jumps; the whole working ramp sits between 10 and 19px.

### Hierarchy
- **Headline** (700, 19px): the single `<h1>` of a page, with an 18px lucide icon before it and an optional muted count after it (13px, 500).
- **Title** (bold, 16px): dialog headings (`<h3>` with a leading icon); the top-bar wordmark sits next to this step (16.5px, 700, 0.3px tracking).
- **Body** (400, 13.5px on `html`): everything not otherwise specified; 13px for nav links, node text, options, toasts.
- **Body dense** (400, 12px to 12.5px): data-grid cells, descriptions under a row title, hints, secondary buttons in toolbars and tabs.
- **Label** (500, 12px, `muted`): field labels above inputs; nav links use the same weight at 13px.
- **Label caps** (600, 11.5px, 0.05em, uppercase, `muted`): column headers of list tables. The same device at 10 to 10.5px (0.03 to 0.1em) marks tags, role badges and option-group headings in the Select.
- **Mono** (400, 11 to 12.5px): SQL and expression textareas (every `<textarea>` is mono by default), cron strings, IDs, paths, queue and run logs, column names in datasource dialogs.
- Emphasis weights in use: 500 (links, primary buttons, labels), 600 (node titles, table headers, badges), 700 (page headline, wordmark). The sign-in wordmark (26px, 600, -0.01em) is the only larger step in the product.

### Named Rules
**The Data Is Mono Rule.** If the user could paste it into a terminal or a query (SQL, expressions, identifiers, cron, logs), it is set in the mono stack. Interface copy never is.

**The Caps Are For Headers Rule.** Uppercase with tracking belongs to table column headers, tags and group headings, at 11.5px or below. Sentences, buttons, nav and page titles are sentence case.

## Layout

Two shells.

**App shell** (`components/AppShell.vue`, given by the layout `layouts/shell.vue` to the pages that ask for it, so the bar stays while they change): a sticky 52px top bar (`--topbar-bg` with `backdrop-filter: blur(8px)`, 1px soft bottom border, z-index 100) holding wordmark, the main nav, global search, the keyboard button (the list of keys) and a settings gear; below it a content column padded 22px 24px and capped at 1440px, or `.fluid` with no cap for the Viewer and lineage. At 760px and below the nav scrolls horizontally inside the bar (hidden scrollbar) and content padding drops to 16px 14px; there is no hamburger.

**Editor shell** (`.app` in `main.css`): a full-viewport CSS grid, columns `200px minmax(0, 1fr) 320px`, rows toolbar / canvas / data view (34vh), separated by 1px gaps that show `--border-soft`. The right panel is resizable by a 7px handle. `minmax(0, 1fr)` is load-bearing: wide previews must not push the panel off-screen.

**The page head** (`main.css`, PAGE HEAD; guarded by `tests/page-head.test.mjs`): every page opens with one `.page-head` row, the title on the left (an `h1` of 19px, weight 700, its 18px icon 9px before it) and the search box and actions on the right, 14px apart and 16px above the content. A description is a `p` inside the head: it takes a row of its own under the title, 12.5px, muted, kept to 80ch. A page adds only its own layout to the head (how wide an editor's name may grow), never a size or a margin for the title; the viewers of reports and dashboards, whose head is their own, use the same title.

**List pages** (`assets/listpage.css`, imported scoped by Flows, Datasources, Connections and siblings): the page head, then one `table.list`, then a right-aligned Pager 14px under it. Action bars do not wrap: protect the button label, never break the bar onto two lines.

Spacing is a loose 2px-grain rhythm rather than a token scale: 4 to 6px inside controls, 8 to 10px between sibling controls, 14 to 16px between blocks, 22 to 24px at the page edge. Table cells are 10px 14px in list tables and 5px 9px in data grids.

Breakpoints in use: 900px (the admin side nav goes horizontal, global search narrows), 760px (top bar), 720px (sign-in side labels hide; the ordering field narrows its columns). Touch is handled by input method, not width: under `pointer: coarse` the small close and mini buttons grow to 32px minimum; on desktop the density is untouched.

Scrollbars are thin (8px), thumb `--border`, transparent track, everywhere.

## Elevation & Depth

Hybrid, tonal first. Depth is mostly the neutral stack (`bg` under `panel` under `panel-2`) plus 1px borders. Shadows are two steps and mark things that float or respond.

### Shadow Vocabulary
- **`--shadow-1`** (`0 1px 2px rgba(0,0,0,0.4)`; light: `0 1px 2px rgba(20,30,60,0.08)`): buttons on hover, nodes at rest, canvas controls.
- **`--shadow-2`** (`0 4px 16px rgba(0,0,0,0.45)`; light: `0 6px 20px rgba(20,30,60,0.12)`; dracula and monokai 0.5 alpha; imperium like light, in a warm brown): everything detached from the page: dialogs, menus, Select panels, toasts, nodes on hover.
- **Focus glow** (`0 0 0 3px` accent at 18% alpha, with the border turning `accent`): focused inputs and open Select triggers.
- **Selected node** (`0 0 0 1px` node accent plus a soft accent glow): the one selected node on the canvas.

Stacking order is fixed: top bar 100, settings menu 200 to 201, dialogs 2000, Select panels 2500 (teleported to `body`, so they sit above a dialog's backdrop), toasts 3000.

Modals sit on `--scrim` with a 2px backdrop blur; the top bar and editor toolbar use an 8px blur over a translucent panel colour. Those are the only two uses of blur.

### Named Rules
**The Flat At Rest Rule.** A surface in the page flow has a border and no shadow. `--shadow-1` answers hover; `--shadow-2` means "this floats above the page".

## Shapes

Softly rounded rectangles, stepped by the size of the thing: 4px for skeleton bars and scrollbar thumbs; 6px (`--radius-small`) for options, tabs and small toolbar links; 8px (`--radius-control`) for every control (buttons, inputs, Select triggers, search box, tags); 10px (`--radius`) for containers (list tables, nodes, menus, Select panels, toasts). These three are written as their token, never as a number: a finish that changes shape redefines the tokens and reaches every corner. Beyond them, 14px is for the largest floating cards (dialogs, the sign-in card) and 999px only for engine badges and similar pills. Borders are always 1px solid, with one exception: a flow node carries a 3px left edge in its category colour, which is the canvas's native way of saying what an operation is. Canvas handles are 11px accent dots with a 2px `bg` ring, centred on the node border, scaling to 1.35 on hover. The mark (`components/ui/BrandMark.vue`, rules in `brand/BRAND.md`) sits directly on the surface with no tile: 26px in the top bar, 40px on sign-in (the full mark, a rounded 3×3 grid), 20px in the editor toolbar (the reduced mark, a 2×2 grid). The channel the flow cuts through the grid is a mask, so it survives every theme and every surface.

## Motion

Tokens on `:root` (`assets/main.css`): one curve, `--ease-out` (`cubic-bezier(0.16, 1, 0.3, 1)`), plus `--ease-sweep` (`cubic-bezier(0.4, 0, 0.2, 1)`) for the buttons' hover sweep alone, so that its middle falls at ~85ms of 240 and the fill is seen crossing, plus `--ease-spring` with `--dur-spring` (0.26s) for the switch's knob alone (a damped spring written as `linear()`, 7% past its place at half its time and back by the end; a bezier with the same overshoot where `linear()` is missing), and three durations, `--dur-1` 0.1s (press feedback, menu exits), `--dur-2` 0.15s (state changes, menu entrances), `--dur-3` 0.22s (panels, toasts). Write transitions with these, never `all`, and on `transform` and `opacity` only for anything that moves; hover growth only under `@media (hover: hover) and (pointer: fine)`.

**Hover language** (the `HOVER LANGUAGE` block of `main.css`; not in the report designer and viewer nor the dashboards). Three more durations: `--dur-tint` 80ms (grid and list rows, menu entries, options: they only tint, they are met hundreds of times a day), `--dur-hover` 140ms (links, tabs, checkboxes), `--dur-icon` 200ms (icons). One answer per kind of control, and it only raises contrast, never changes weight or layout: a row's name (`.rowlink`, Explore's names) turns `accent` and its underline comes in; a prose link draws its underline from the left; the top bar's links and the editor's view tabs grow a half-strength `accent` line from the centre where the current one carries it in full; a palette item widens its category bar; checkboxes and radios take a 3px `--tint-accent` halo; nodes rise to `--shadow-2`, handles grow, edges turn `accent`. An action's lucide icon (`svg.lucide-<name>`) moves once by its meaning (never inside a menu entry or an option, which only tint): reload turns half (`refresh-cw` 180deg), add and close a quarter, chevrons and arrows 1.5 to 2px their way, download drops, upload and external links rise, settings 60deg, play steps forward, search and eye grow 10%, the bin tips 8deg, the pencil 12deg, a schedule's calendar-clock ticks 12deg; the «…» of more actions ripples its three dots once, left to right (2.5px, 420ms, staggered 60ms). The top bar's places move too, each by what it holds: Explore's tree steps in, Flows steps to the next, Datasources lifts, Analysis's bars rise from their floor, Connections plugs in, Scripting's prompt moves on, Lineage grows, the Assistant sparkles, Runs turns back, Administration's shield grows. Motion only for a fine pointer and without reduced motion: on touch and under reduced motion the hover is the colour change alone.

Overlays arrive and leave instead of popping, through shared CSS transitions in `main.css` (interruptible, so a quick reopen never restarts from zero), and leaving is always quicker than arriving and ignores clicks. Dialogs (`<Transition name="dlg">`): the veil fades in over 160ms and the card grows from `scale(0.97)` at the centre over 180ms; they leave with a 120ms fade. Opened by a press, a dialog starts a quarter of the way to the button (150px at most) and goes back there when the pointer closes it (`composables/dialogRise.ts`). Side panels (`veil` + `drawer`): slide in from the right edge over 0.22s and back out through it over 160ms. Menus anchored to a button (`pop`): grow from their top right corner over 0.15s, fade out over 0.1s, and appear without motion when opened from the keyboard. Toasts enter from the right edge and leave through it, faster. A detail that opens under its row (`unfold`, a run's detail in Runs): the row below is pushed down as the detail's only grid row grows from 0 over 0.22s while it fades in, and comes back over 0.15s; a person's sessions in Audit, which are table rows and have no height to grow, fade in over 0.15s. A node someone adds to the canvas arrives once (`node-new`: the card inside fades and grows from `scale(0.96)` over 0.15s; never Vue Flow's wrapper, whose transform is the node's position), while a flow that loads stands there at once. A step inserted in a chain makes room for itself: the nodes after it slide on over 180ms with `--ease-out`, by their positions (a frame at a time, for the nodes of that slide only, so the edges follow their nodes; «Tidy the flow» puts the nodes in order in the same way, while the view goes to frame the places they are going to), never by a CSS transition on Vue Flow's wrapper, which would make every drag rubbery; a drag that starts ends the slide at once, and the saved flow holds the final positions from the first frame (one Undo step). Under `prefers-reduced-motion: reduce` all of them keep only a short fade, the node none, and the slide is a jump.

**What shows where something went** (each once, none of them from the keyboard, all of them gone under `prefers-reduced-motion: reduce`, where the change is there at once). *The mark of a chosen tab or segment* slides from the old item to the new one over 0.15s (`v-roving.slide`, `composables/slideMark.ts`): the item is chosen from the first frame, words and colours, and a copy of its look (read from the page, so a finish or a theme needs nothing) makes the trip; pressed again on the way, it goes on from where it is. It is on every row of tabs or segments whose chosen item is marked by an outline, a tint or a line (the editor, Explore, Runs, Audit, Lineage, the Viewer, the data APIs, the models, the report designer, the charts' types, the share and API dialogs, Administration and its column, where it goes `.under` the words); not on a contract's severity, whose fill is a meaning. The top bar has it too: the bar is one for all its pages, so the mark goes to the new place at the click, not when the page is there, from and to the menus as well (`pointBar`, `slideBar`). *The Home's widgets* that a move, a resize, an Undo or a Reset displaces slide to their new place over 0.18s (`composables/boardSlide.ts`); the one under the hand follows the hand by cells. *A node whose work has gone well* wears a tick on its top border for four seconds (`NodeTick.vue`, `composables/useTicks.ts`): an Output when its run succeeds, and a step of a flow group when it succeeds in the run on screen, in `accent-2`; a step when a preview has just put its copy in the cache, in `--cache-ring`, the colour of the halo that stays. The tick is drawn in 0.22s while one wave leaves the node's border in 0.3s; under reduced motion it is simply there. A flow that opens with steps already cached, or a group whose run is already over, ticks nothing. *A «Copy» button* swaps its icon for a tick drawn in 0.15s once the text is in the clipboard (`CopyMark.vue`), from the keyboard too: it is an answer, not a way. *A run that has gone well* sends one wave along what led to the Output (`composables/flowWave.ts`), and *a publication* one along the whole flow, in `accent`, while its state beside the name turns to «Published» with a tick drawn where the dot was: a light in `accent-2` leaves the sources, reaches each step once all that enters it has arrived, and the Output's tick is drawn as it gets there; 130ms a step, 0.8s at most for a flow of any length (a longer one goes faster), and only on the canvas someone is looking at: with the tab hidden, or under reduced motion, the tick alone. *Two nodes just joined* by hand: the light goes once along the new edge, 0.22s, and the node it reaches answers. *A flow the assistant builds* is built in the same order, each new node growing from `scale(0.9)` once the edge that leads to it is drawn, then all it touched glows; what was there already stands still, and it is one Undo step with the final positions from the first frame. *The path of an element chosen in the Lineage*: what it comes from and what follows from it stay as they are and light up outwards from it, one step at a time, once; the rest steps back (nodes to 35%, whole again under the pointer, edges to 18%) for as long as it is chosen, and a click on the canvas brings all of it back. No edge of the Lineage moves by itself: its kind is its colour, its dashes and its words. In all three a drag ends the motion at once. *A new theme* opens in a circle from where it was pressed over 0.42s (`composables/useTheme.ts`, the one place with a View Transition, and `ease-in-out` because the edge crosses the whole screen instead of arriving in a place); chosen from the keyboard, under reduced motion or in a browser without them, the colours change at once. *Signing in*, the mark goes from the card to its place in the bar over 0.45s while the Home opens under it (`composables/brandFlight.ts`): the one thing that ever travels between two pages, once a day, from Enter too. The names of what is opened do not (tried twice: a word that flies out of a list disorients). *In Explore*, a row or a card that is deleted, moved or added fades, and the others slide to close the gap or make room over 0.18s; the list of a folder one goes into comes in from the right by 14px, and from the left going back up. *«Expand» of the preview* grows to its height over 0.22s, by its height (the one layout property that moves: the canvas must give way, not be covered), never while the handle is dragged. *What the Home reads again by itself* (every 30 seconds, all its widgets at once: `composables/homeBeat.ts`) says what is new and only that: a row that was not there fades in with a tint of `accent` that goes in 1.6s, longer than the grid's columns because nobody asked for it, while the others make room; a number that has changed comes in by 7px over 0.22s, from below when it went up and from above when it went down, with the same tint (`v-news`, `composables/tint.ts`); a new bar of the flow runs grows as the others step left. A time that passes («3 minutes ago»), the first reading and the rows a person asked for by changing a widget's options are not news. The other pages that read themselves again say it in the same way: the Queue's numbers and jobs, a flow's outcome in Flows, the workers and the Git state in Administration, the pods of a data API. *A «Save» that has saved* wears for two seconds the tick a «Copy» does (`composables/useSaved.ts`), from the keyboard too; not in the dashboard designer. *A query or a script run from its page* that goes well draws the same tick beside its result, and its run enters the history from the top. *A new version*, saved or restored, enters the list of versions from the top with the tint, and the others make room. *The rows of a list that changes* (`v-rows`, `composables/rowsSlide.ts`: Runs, Flows, Datasources, Connections, Dashboards, Reports, the stream events, the trash, the queue, Audit, Scripting, the Bayesian models, the Assistant's conversations, a data API's keys, and Explore's kinds and search): the ones that stay slide to their new place over 0.18s, the new ones fade in over 0.15s, and a page turned with a press comes in whole from its side by 14px over 0.2s. It answers to rows that come, go or change order and to nothing else: a row that opens or a number that is refreshed moves nothing. In the queue a job that starts goes from the ones waiting up to the ones running. A list never gives way to a skeleton once it has rows: it stays while the next ones are on their way, and dims only after 0.2s of waiting (`.paged`, `aria-busy`). *The cards of a flow group, the Viewer's fields* make room in the same way; the one under the hand is where the hand left it. *A flow group that runs*: when the whole of a step has gone well, a light goes down from its name to the next one's in 0.26s and what runs there answers (`composables/stepLight.ts`). *The columns of the data grid* (`composables/columnsSlide.ts`) slide over 0.18s when they are arranged by hand in the Viewer; a column that was not there, there or in the editor after the step that adds it, comes in with a tint of `accent` that goes in 0.7s. *The canvases of the semantic and of the Bayesian models*: a join or a link just made is lit as two nodes of a flow are, and «Arrange» slides the tables as «Tidy the flow» does its nodes, the view with them on the same clock, 0.3s, so that no table leaves it on the way (`composables/useNodeSlide.ts`). *A connection's test* that goes well draws its tick; one that fails only fades in. *A run that fails* sends the same wave in `accent`, from the sources to the step that failed (`composables/failedStep.ts`), and that step keeps a border in `danger` and a cross on it, drawn once, until it is changed or the flow runs again; when the error does not name one step for certain, none is marked. *The tests of a flow* answer in order: their ticks are drawn from the top down, 40ms apart. *The rows of a form* (the lists of a step's parameters, a test's rules, a source's filters, the Viewer's filters and computed fields) make room as those of a list do (`v-rows`, each row known by `composables/rowKeys.ts`, never by its place); a form that is rebuilt for another step moves nothing. *The cluster's map*: the square of a new pod grows in its place, that of one that goes closes up, and one that restarts gives a single beat. *The bar of the changes to save* in Settings rises from the bottom edge and goes back through it. *A choice list* (`Select.vue`) opens out of its field, downwards or upwards, whichever way it has room; from the keyboard it is there at once. *The panel of a node* comes in from the side of the node that was pressed, by 10px over 0.16s from 30%: it is seen all day, so no longer and no further than that. *An answer of the assistants*: its words fade in over 0.28s as they arrive (`MarkdownLite.vue`, `live`), and an answer already there does not. *A sign-in that is refused* shakes the card once, 0.34s, from Enter too: it is an answer. *A new page's* content settles from 6px above over `--dur-arrive` (0.2s) while it fades in from 60%: never from below, for the reason the arrivals give. *The editor of a Bayesian model* does what the flow editor does (a template is built in front of the person, the inspector comes in from the node's side, the terms of a sum make room), and four things of its own. *The curve of a prior* that changes under the numbers turns from the old one into the new in 0.26s (`composables/priorMorph.ts`): the axes are the new ones from the first frame and the old form is drawn on them, as narrow or as wide as it truly is there, because a chart that always fills its box said nothing of a prior ten times as wide. *A node put in another box* slides there, the view with it when the place is out of sight, and a copy comes out of its original. *What an answer changed* is lit once on the canvas in `accent`; what keeps the model from being saved, and the node of «Show in the graph», twice in `danger` (or `warning`), since those nodes are red already. *The lines of the Stan program* a change has written are tinted for 1.6s, and the panel never scrolls to them. An undo moves nothing on the canvas.

**Arrivals** (the `ARRIVALS` block of `main.css`, `composables/arrive.ts`). What takes a skeleton's place arrives instead of popping in, once, when what was loading is there. A list comes in as a list: its first eight items one after another, 28ms apart, each over 0.2s with `--ease-out` (a fade while it settles into place from 4px above, never from below, which would lengthen for a moment the box it scrolls in; table rows only fade, because a collapsed table draws its own rules), the rest with the eighth, so a list of any length is whole in under half a second and every row answers the pointer from its first frame. A list is a table's body, or children that are alike (same tag, same first class): the Home's widgets, the flows, a widget's rows. Anything else (an empty-state line, the panes of an editor, the sections of a page) comes in whole with one 0.2s fade: a work surface never comes in by pieces. The skeleton says when it goes: `SkeletonRows` by itself, a hand-made `.sk` line with `v-skeleton`; the page writes nothing. A list that is already there does not arrive again: what a filter or a page changes in it is told by its rows (above), and the data grid never arrives. Under `prefers-reduced-motion: reduce` one 0.15s fade, with no order.

**Motion that answers and waits** (the rules first). Motion never makes anyone wait: what is new is readable, focused and clickable from the first frame. What comes from the keyboard is there at once. Under `prefers-reduced-motion: reduce` the function stays and the travel goes. The interface is optimistic (rename, move, star, Run, delete) and puts things back, with the reason, when the server refuses (`composables/optimistic.ts`: a shake and a red tint). Tried and dropped: names that fly between pages, motion in the dashboard designer, View Transitions between pages, motion on a click on a dashboard's chart.

| What | How it moves, and how long | Where |
|---|---|---|
| A page or folder seen before | there at the first frame from memory, read again behind; first reading on a pointer (80ms) or focus (160ms) that rests on a link | `lastSeen.ts`, `intent.ts`, `screenCache.ts` (10 min) |
| The palette (Ctrl/⌘+K) | a press on the search field grows into it (280ms) and back (200ms); from the key, no motion | `paletteMotion.ts` |
| The panel of the bar's menus | with one open, a pointer resting 80ms on another moves and resizes it in 120ms | `menuSlide.ts` |
| Letters of `g` | after 300ms over the bar's items, for 6s; the one pressed lights | `goLetters.ts` |
| A delete with Undo | the row leaves, the others close up; back, it is lit | `pendingDelete.ts` (6s) |
| A run | a spark from the button to the ring in the bar; on the Runs page an ending run slides into its row | `runFlight.ts`, `runsInFlight.ts`, `useLiveRuns.ts` |
| A node computing | past 300ms an arc round its border, past 2s the seconds and a way out; it closes on the answer (260ms) | `nodeWork.ts` |
| Into a node | the view goes to it (320ms) and back (260ms) | `useNodeEnter.ts` |
| Linking, dragging, dropping files | the nodes that cannot take a thread step back; a link opens for the step held over it; guide lines; the source fills as the file leaves | `useFlowLink.ts`, `useFlowSplice.ts`, `useFlowGuides.ts`, `useFileDrop.ts` |
| Rows put in order | they slide (150ms) while the numbers of the rows stand still | `orderSlide.ts` |
| A dashboard's new numbers | marks and value axis together, frame by frame (250ms; a first drawing grows, 350ms); not past 300 points or four charts | `dashboardMorph.ts` |
| A tile grown to the window | from its place (220ms) and back (150ms) | `dashboardExpand.ts` |
| Lineage recentred | what stays slides with the camera (300ms), the new comes out of its neighbour | `lineageTravel.ts` |
| Lineage pointed at | the objects of a count light and the rest dims (120ms); a light goes down the way from the source to the stale object | `lineageFocus.ts`, `lineageEvidence.ts` |
| A row, a widget in the hand | the real one rises and stays under the pointer, the others make room (200ms); it settles with a spring that has the hand's speed (300ms), a widget glides to its place (180ms); Esc takes it home | `handSort.ts`, `homeHand.ts` |
| Several rows in the hand | they gather under it as a pile with their number, and go back if it is left nowhere | `rowGroup.ts`, `rowDrag.ts` |
| A dashboard to the full screen | each tile from where it was to its place (280ms) and back (200ms); the browser's own full screen comes after | `dashboardWall.ts` |
| A chart that changes kind | the old drawing stays, dimmed, until the answer; the new one is born from its own zero | `chartSnapshot.ts` |
| A dialog whose fields change | its box grows (220ms) or shortens (180ms) with what stays in it; only for the pointer | `dialogSize.ts` (`resizes`) |
| The hour of a schedule | the column follows the hand by quarters of an hour, or goes to the new time (240ms) | `WeekStrip.vue`, `cronWeek.ts` |
| The assistant's steps | outlines on the canvas, a light round the one being tried; they land as nodes one after another (180ms each) | `useAssistantSketch.ts` |
| A flow's tests | a mark at the foot of each node checked, 40ms apart, then one red light to those that failed; green leaves after 4s | `useTestMarks.ts` |
| A text beside another | the common lines slide to make room (220ms); after a restore the changed lines stay lit 1.6s | `textDiffLight.ts` |
| The kind of a join | the area clicked on the two circles fills or empties (160ms) | `joinCircles.ts` |
| A semantic model's tables | they slide to their places (180ms), and with «Arrange», an Undo or a table added the view goes with them (300ms, one clock); what is taken off fades where it was (150ms); a table dropped lands where its shape was shown | `useCardsOnTheirWay.ts`, `semanticCanvasMotion.ts` |
| A join pulled by hand | the tables that cannot take it step back (150ms) and say why; the row under the hand holds the thread, a dot of nine pixels does not have to be aimed at | `useJoinThread.ts`, `SmJoinThread.vue` |
| What an element of the model reads | its columns light one after another (180ms, 40ms apart), then one light goes up to the facts; they stay lit while it is chosen | `useReadsLight.ts`, `semanticReads.ts` |
| A hierarchy in an answer | its rows come out from under the value pressed as one sheet, joined to the rows it pushes down (200ms), and go back (150ms); the row pressed and the columns do not move by a pixel; only the rows in sight are animated | `semanticDrill.ts`, `SmAnswerTable.vue` |
| The path of an answer | a light goes from the table that was read to the answer, and the bars of the rows grow beside each other | `SmAnswerPath.vue` |
| The fields of a question | the chip in the hand moves between the wells, a line says where it lands and the others make room | `SemanticQuestionPicker.vue`, `semanticWells.ts` |
| A part of the model | its page comes in from the right by 14px in the list's place (200ms), and going back the list has its row lit | `semanticPanel.ts` |
| A check, a publication, a write | a light along the joins, in their order, then the ticks; a table with a problem keeps its mark | `useSemanticStory.ts`, `semanticStory.ts` |
| The tour's light | the dark stays still, the light travels to the next anchor (320ms); if the page changes it closes and opens again there | `tourLight.ts` |

The files are in `composables/`.

`dialogSize.ts` animates the real height of the card (in «From database» the width too): the one exception, with a detail that opens under its row, to «`transform` and `opacity` only», because a translation would send the footer down and back. What the hand holds is written with `translate`, never through Vue, one write a frame. Nothing here runs at rest: a page nobody touches has no animation going. On a diagram of many cards a gesture marks only the cards it is about: a colour, not an opacity, on what is there by the hundred (each opacity is a layer), an attribute no other page's rule ends on, and no `:not(… *)` in a style sheet of the whole app, which has everything inside worked out again at each class that changes.

A hierarchy is always a **drill down**: the value pressed stays with its numbers and what it is made of opens under it. It is never swapped for its own values.

## Components

### Buttons
Small, quiet, tactile: the default button is a neutral chip, and the press is felt.
- **Shape:** 8px radius, 6px 12px padding, inline-flex with a 6px gap for a leading lucide icon; inherits the body font.
- **Default:** `panel-2` fill, `border` outline, `text` colour.
- **Primary (`.primary`, and `.btn-link` for anchors):** `--grad-accent` fill, transparent border, `--on-accent` text, weight 500. One per view or dialog footer.
- **Danger (`.danger`):** `danger` outline and `danger-text` at rest (global, `main.css`); on hover it does not fill, it tints: `--tint-danger` (12% of `danger`) sweeps in and the text keeps its colour all along. `--danger-text` is the red as text (danger buttons, the rows' danger actions), at least 4.5:1 on `panel-2` with and without the tint in every theme; `--danger` stays the state colour.
- **Mini (`.mini`):** 3px 8px, 24px minimum height (the AA target floor), for row actions and pager arrows.
- **Hover sweep:** on buttons with a label (plain, `.primary`, `.danger`, `.btn-link`) a fill slides in from the left: a `::before` under the content, `clip-path: inset(0 100% 0 0)` → `inset(0)`, 240ms `--ease-sweep` in, 120ms ease-out out. Plain buttons take `--tint-accent` (and the `accent` border with `--shadow-1`); primaries take `--sweep-primary`, a veil that pushes the gradient away from `--on-accent` (darker under white text, lighter under Dracula's and Monokai's dark text), so the hover only raises contrast, plus the accent glow; danger takes `--tint-danger`. Only under `(hover: hover) and (pointer: fine)`. Never on mini, icon-only (`aria-label`), tab (also `.viewtabs`), segment, menu, list or option buttons, nor disabled ones: those keep a plain colour change (mini: `--dur-1`). Under reduced motion the fill fades in place over 100ms.
- **Active / disabled:** `:active` shrinks to `scale(0.97)` in `--dur-1` (none under reduced motion); disabled is 45% opacity, no shadow, no press, no sweep.
- **Focus:** `:focus-visible` only: `outline: 2px solid var(--accent); outline-offset: 2px`. Outline, not box-shadow, so it follows the theme and does not fight the hover shadow.
- **Busy:** the leading icon is replaced by a spinner (lucide `Loader` with `.spin`, 1s linear) and the label changes to the progressive form; the button is disabled.

### Inputs / Fields
- **Style:** `bg-soft` fill, 1px `control-border`, 8px radius, 6px 10px padding, full width, body font. Applies to text, email, password, number, date, time, datetime-local, `select`, `textarea`.
- **Focus:** border `accent` plus the 3px focus glow; no outline.
- **Textarea:** mono stack, vertical resize only.
- **Labels:** above the field, 12px, `muted` (500 where emphasised); hints below at 12px `muted`; errors in `danger`, with `role="alert"` when they appear after submit.
- **Autofill** is repainted to `bg-soft` and `text` so the browser's light autofill never breaks a dark theme; native pickers follow the theme through `color-scheme`.
- **Search box (list pages):** a `panel` pill with a 14px search icon and a borderless 220px input inside.

### Switch (`[role="switch"]`, `assets/main.css`)
The on/off of a setting or of a function: «Contract active», «Automatic backups», «Overwrite if it already exists», a webhook's Active, a version's Internet access, a yes/no option of a node or of a report item. If the label reads as «X: on / off», it is a switch. A checkbox stays for a choice in a set: columns, sheets, values, events, groups, formats, the parts a dbt export includes, the rows of a table, «select all», a consent («I understand…»), a new account's roles.
- **One style, hung on the role**, so the look and what a screen reader hears never part: a native `<input type="checkbox" role="switch">` (v-model, forms, `disabled`, the label and Space are the checkbox's own; the label stays clickable and is the name), or a `<button role="switch" :aria-checked>` with an `aria-label` where the state comes back from the server (a webhook, a version's Internet access). No component, no class, no local variant.
- **Shape:** a 32×18 pill, 1px `control-border` on `bg-soft` (the Control Border Rule: 3:1 at least on `bg` and `panel` in every theme); the knob a 12px circle in `muted`, 2px from the edge, with `--shadow-1` (soft, offset down). On: the track is `accent`, the knob `on-accent`, 14px to the right. The state is the knob's place, never the colour alone. The target is 36×24 through an invisible `::after` (taller under `pointer: coarse`), plus the label.
- **Motion:** pressed, the knob gives: it widens by a quarter towards the side it will go to, anchored where it rests (`scaleX(1.25)` from its resting edge, `--dur-1`). Released, it slides across in `--dur-spring` on `--ease-spring`, about a pixel past its place at 130ms and back, a circle again, while the track's colour fades over `--dur-3`. Transitions on `transform` and colour, never keyframes: a second click takes the knob from where it is. Space moves it the same way. Under reduced motion the colour fades in 100ms and the knob changes place in 80ms, with no give and no spring.
- **States:** hover is the checkboxes' 3px `--tint-accent` halo (fine pointer); `:focus-visible` the buttons' ring, `2px solid var(--accent)` at 2px; disabled 45% opacity, no motion. Under forced colours the system's own, the knob still saying the state.

### Select (`components/ui/Select.vue`)
The product's own dropdown, used instead of native `<select>` wherever options are dynamic. The trigger is styled as an input (same fill, `control-border`, radius, focus glow when open) with a chevron that flips. The panel is teleported to `body`: `panel` fill, `border`, 10px radius, `--shadow-2`, 280px max height, 4px padding. Options are 13px on 6px-radius rows; the highlighted row is `panel-2`, the selected one is `accent-hi` with a check. A search box appears automatically above 8 options (or when `searchable` is set) and stays fixed while the list scrolls. Groups get a 10px uppercase heading. Contextual widths are set by modifier classes in `main.css`, not inline.

### Tables
- **List table (`table.list`):** `panel` fill inside a 1px `border` with 10px radius and clipped corners; header row `panel-2`, label-caps in `muted`; rows separated by `border-soft`, last row unruled; the whole row tints `panel-2` on hover. The first cell is a `.rowlink` (icon plus 500-weight name, `accent` on hover) with an optional 12px muted description under it; actions sit right-aligned as mini buttons.
- **Data grid (`DataGrid.vue`, the only one: editor preview, Viewer, datasource panel, SQL scripts, the assistant's tables):** 12px, every cell ruled with `border-soft`, 5px 9px padding, no wrapping; it scrolls in its own box and draws only the rows in view (fixed column widths measured once per result, in the page's own type with tabular figures, on the ~8 longest values of each column plus a character and two pixels of air, and again when the fonts finish loading; the same columns again never narrow, so nothing moves while scrolling, nothing jumps when rows arrive under a header named before them, and nothing is cut below a column's cap; a value wider than its cell gets its exact value as a tooltip when pointed at); sticky header on `panel-2` with the name in `text` at 600 (a button: where the surface profiles its columns it opens the column's profile, elsewhere it copies the name; its accessible name is the column's, the keys described once by a hidden hint) and the short type under it in 11px mono `muted` (`Datetime(us)`, `Decimal(38, 2)`; the engine's full name in the tooltip), plus the step's mark in `accent-hi` words (`new`, `renamed`, `type changed`) against the step's input, which arrives with the rows whenever the step before is known to the page; ruled with an inset shadow so the rule survives the scroll; under the type, where the surface profiles its columns, a 2px hairline filled in proportion to the column's nulls in `--op-nulls-ink` (the null-handling category's violet, darker on the light themes: 3:1 at least on `panel-2`) on a `muted` 24% track, and «33% ∅» after the type when the line has room (a part with no room goes to a hidden second line, never cut); nothing at all for a column with no nulls, a grey track with a shimmer (none under reduced motion) only while the profile is asked; the share in the tooltip and, once, for the screen reader, only when there are nulls; row numbers pinned on the left in 11px `muted`, row headers for a screen reader, ruled on their right like the header and casting `--shadow-pin` once the columns scroll under them (a class flipped from the scroll frame; the first pixel a collapsed border leaves unpainted is covered); numbers right-aligned with the same decimals on a whole column (up to four, two once the column reaches a thousand), the exact value in the tooltip and in a copy (selected cells copy as tab-separated exact values); integers grouped like every count of the interface (`42,007,616`, `42.007.616`) unless the column's name says identifier, code, year or period (`id`, `*_id`, `cap`, `anno`, `codice_*`, `*_code`, `partita_iva`, `periodo`: the rule in `previewGrid.ts`, `groupsThousands`); a long text cut at 28em, and a column that reaches the cap gives every value its tooltip; the row and the column under the pointer tint `--row-hover` at once (the column through its `<col>`); zebra `--row-even` by the row's own index; nulls are an upright `∅` in `muted`, every row one height (a 15px line); errors sit in a framed `--tint-danger` block with an icon. The keyboard: an ARIA grid with one tab stop, an active cell the arrows move (up into the names), Home and End, Ctrl+Home and Ctrl+End, Page Up and Page Down, past the rows drawn too, its focus a 2px `accent` ring inside the cell, drawn from the grid's own state after a key (Chromium gives no `:focus-visible` after Ctrl+Home), Ctrl+Home to the first cell, not the header; Ctrl+C copies its exact value (a name from a header), Enter opens its column's profile; a keyboard icon in the bar above lists the keys. The profile is a 300px `panel` card teleported under the header (`--shadow-2`, 10px radius, `role="dialog"`, the focus on the card itself so that a second Enter does nothing, its figures its description, ← and → to the column beside, Esc back on that column's name, a press anywhere outside closes it): first which rows the figures are of («First 100,000 of 42,007,616 rows», «All 764 rows», 11.5px `muted`), then the distinct values («1,204 in the sample», «≈» only from an engine that estimates), a number's or a date's min and max in the column's own format with a small `muted` «all rows» when they are exact for every row, a text's lengths (never an alphabetical range), then the values: a key («Unique in the sample, likely a key», nothing asked), a number's histogram (20 bars in `accent-hi` at 75% on a `border` floor, min and max under it, each bar's interval and rows in its tooltip), or the five most frequent values, each over a 2px bar of its share with its percentage, and ∅ among them in `--op-nulls-ink` when there are nulls; each value has two quiet 22px icon buttons, Filter to this value and Exclude (the editor adds a Filter step after the node, the Viewer a filter), the ∅ line «Fill nulls…» in the editor; a profile that did not come says why, with «Try again»; and «Copy name». While another node computes, its columns are named at once over a skeleton when the page knows them (at full contrast), the old rows dim to 42% under the same columns, and the old header dims with them when the new columns are not known; the grid is `aria-busy`; `aria-rowcount` is the real total when known, -1 otherwise. The rows-and-columns sentence is one for the whole product: «First 100 of 764 rows · 13 columns», «First 100 of more than 10,000,000 rows», «First 100 rows» while the real count is not known. In the editor it sits in the tab bar after the tabs, the node's name first and in place (its label, or the operation and what it works on: «Group by regione, segmento», «Join on ordine_id», cut at 44 characters), the later parts added after it: «Computing…» only past 300 ms, the seconds past 2 s, then the count, the columns and «N columns removed» (no place kept for it beforehand), a button opening the list of the columns removed under itself (a Pivot's spread and value columns are not removed), and, when the step before is over the cache cap, «over the cache cap» with a small refresh icon, a button opening what it means (the node carries the same fact as a 16px mark in `--warning` on its top border); a screen reader hears it once a click, when everything has arrived. The tab bar is a size container and the sentence never breaks in a word: as it narrows, «Use a sample» (offered when the source holds more than a million rows, never for the time alone) goes into a «…» menu, then the cache's mark keeps its icon (its name kept for the screen reader), then «N columns removed» becomes «−N»; the node's name keeps 14 characters at least (whole in its tooltip), and a part still without room goes to a hidden second line (the whole sentence in the summary's tooltip); the focus rings of its buttons have room inside the clip. A count that failed says why in its tooltip, with a small «Count again». The Table and Chart tabs are a row of tabs (`role="tablist"`, the chosen one `aria-selected`), in the editor and the Viewer; the Viewer's table keeps its columns' widths instead of stretching to the box, and keeps «of N» on the dimmed rows of the last Apply until the new ones come. Cancel (or Esc, from the preview or the canvas, even in the moment after the click) leaves «Compute again» in the grid's place, with the focus; pressing it gives the focus back to the preview's region. Where the surface arranges its columns by hand (`arrange`, the Viewer alone): a name is grabbed (`grab` cursor; a click still opens its profile) and dragged along the header, the column dimmed to 42% in its place while it travels and a 2px `accent` line with a 2px 14% halo, the table's height, marking the slot between two names (none on the column's own slot); released outside the table the column leaves; an 18px × sits at the name's right edge under a fine pointer's hover, and the profile's footer has Move left, Move right and Remove (the touch's way). A column named before its values came (`waiting`) has skeleton bars in its cells, never ∅, while the other columns keep their rows.
- **The Viewer's fields and three areas (`pages/viewer.vue`, `components/viewer/FieldShelf.vue`, rules in `composables/viewerColumns.ts`, the drag in `composables/fieldDrag.ts`):** a 232px rail (204px under 1180px) in a 1px `border`, 10px radius, left of the settings: «Fields» and their count, «Clear» and «Add all» as mini buttons, a filter box above 8 fields, then the list, in the report designer's row language: a 13px lucide icon of the kind (`muted`; `accent-hi` with a 12px check after the name once the field is on an area; `--violet` for a computed field), the name in mono 12px, the short type in mono 10.5px `muted` at the right (it gives way before the name does), the description under it in 11px `muted` on one line; `panel-2` on hover, `grab` cursor, the browser's own drag image as the ghost; a «…» at the row's right (under a fine pointer's hover, always on a coarse one) opens a small menu of where the field can go. The result panel's Table tab is a cross table's face, three areas ruled off from each other with 1px `border`, on `bg-soft`, never cards: **Columns** a strip across the top, **Rows** a 168px column down the left (148px under 1180px), **Measures** a strip over the result, each with its name in label-caps (10.5px, 600, 0.05em, `muted`, a 12px icon before it) and, empty, one 12px `muted` line saying what to drop. Before the first field the middle is the Measures area whole, and under its line one 15px/600 sentence, a 13px `muted` one saying what the three areas make and that nothing is read yet, and the rows and fields from the datasource's metadata in 12.5px tabular `muted`; no icon, no illustration. A field on an area is a chip: 26px high (34px on a coarse pointer), 1px `control-border`, 6px radius, `panel-2`, the name in mono 12px, a 22px × at its right, and on a measure its function before the name as a borderless Select in `accent-hi` (`sum | ricavo`); a measure a cross table does not show is dashed with its name `muted`. Drop targets speak the designer's language: a 1.5px dashed outline in `control-border` 4px inside each area while a field is in the air (Filters and the chart's two places «Axis or category» and «Value» too), `accent` with a 10% `accent` fill under the pointer, a 2px `accent` line between two chips where the field would land (none on its own slot); a place that does not take the field is no target. The rail turns dashed `danger` and says «Release to take X off the table» while a column's name is dragged out of a table of rows. Nothing else moves: no entrance for a column beyond the skeleton giving way to its values.
- **Pager:** right-aligned, 13px, mini chevron buttons, 14px above.
- **Explore's sheet (`ProjectBrowser.vue`):** the folder's content is one surface, as the list tables of the other pages: `panel`, 1px `border`, `--radius`, `--shadow-1`, 6px of padding around the rows (3px on a phone). The kind filter is its heading, over a `border-soft` rule, and is absent when the folder holds one kind only; loading, the empty folder and a filter with no match stay inside it, so the page keeps its shape. The band of recent items and failed runs above it at the top level is the same surface. Nothing of the list is laid straight on the page: a finish would back it with a square slab.
- **Explore rows (`ProjectBrowser.vue`):** a row that opens something (a folder, a flow, a saved view, a connection's dialog) opens from anywhere on it. The real control is still the name (a button or a link), so keyboard and screen readers have one stop per row; a click elsewhere on the row does what the name does, except on the actions column, on another control, or when it ends a text selection. Ctrl/Cmd/Shift-click and middle-click open flows and views in a new tab. It reads as a button: pointer cursor, an 8px-rounded band in `--tint-accent` with the name in `accent` on hover and when the name has keyboard focus, a stronger accent band while pressed. Rows that open nothing (datasources) keep the quiet `--row-hover` and the default cursor: a highlight promises a click only where there is one.

### Tags, badges, status lines
- **Tag:** 10px uppercase, 0.04em, `muted` on `panel-2` with a `border`, 8px radius, 1px 7px.
- **Engine badge:** 11px, 600, pill, tinted with its engine colour at 12% fill and 35% border.
- **Outcome lines (`.okline` / `.koline`):** 12px, icon plus text in `accent-2` or `danger`. Outcome is always icon and words, never colour alone.

### Navigation
Top-bar links are 13px, 500, `muted`, full bar height with a 15px-class lucide icon; hover turns `text`; the current section is `text` with a 2px `accent` underline on the bar's bottom edge (a matching transparent top border keeps the label centred). The settings gear opens a 230px `panel` menu (10px radius, `--shadow-2`) holding the user, role badge, theme chips, preferred engine, language and sign out; Esc or a click outside closes it (`usePopover`), with no backdrop over the bar. Analysis, Scripting and Administration share one panel (`BarMenu.vue`): a press opens it, and with it open a resting pointer or ← → take it to another menu. View tabs in the editor (`.viewtabs`) are small buttons with a 2px bottom border that turns `accent` over a `--tint-accent` fill when active.

### Keyboard
One listener for the whole app (`components/ui/AppKeys.vue`, mounted in `app.vue`; the rules are pure functions in `composables/appKeys.ts`) and one list of keys (`composables/useKeyHelp.ts`).

**Keys of every page**, outside the public ones (sign-in, a shared link): `g` then a letter goes to a place of the top bar (`g e` Explore, `g f` Flows, `g d` Datasources, `g l` Lineage, `g v` Viewer, `g p` Reports, `g b` Dashboards, `g a` Assistant, `g c` Connections, `g s` Scripting, `g r` Runs, `g m` Admin, `g q` Queue, `g o` Monitoring, `g n` Performance, `g t` Cluster, `g u` Audit): the letter is in the place's English name and is the same in every language, the table (`NAV_SECTIONS`) is the one the bar draws its links from, so a key leads only where this person has a link, and it navigates as the link does. `g` waits 1.5 s for its letter; a character that is no place is dropped, so that it never reaches the page as a key of its own. `,` and `.` click the previous and the next item of the page's main row of sub-tabs, going round. `/` focuses the page's own search box (Explore's filter, a list page's search), the top bar's search where there is none. `?` opens the list. After 300ms of pause on `g` the bar shows the letters, and the wait grows to 6 s.

**The palette** (`CommandPalette.vue`): Ctrl+K (⌘K on a Mac), from every page and from a field, except inside the code editor, where it starts the editor's own chords. Tab on an object lists what can be done with it, Ctrl/⌘+Enter opens in a new tab.

**Elsewhere.** Ctrl/⌘+Z takes back a delete still waiting, on the page where it was made and outside fields. Alt+N or F8 reaches the newest toast. The space bar opens a quick look into a row of Explore, Flows or Datasources (Shift+Space steps into it). On a data grid `s` sorts where the grid can, `p` shows the columns' shapes, `/` finds a column in a table wider than its box. On a dashboard `e` grows the tile under the pointer or the focus. In Explore `x` picks the row and Shift+X a range. In «Reorder columns» the arrows walk and Shift+arrow moves the column.

**When they rest.** Never while typing (inputs, textareas, selects, contenteditable, Monaco, CodeMirror, `.nokey`, an ARIA textbox or combobox), never with Ctrl, ⌘ or Alt, never with a dialog, a menu or a Select open. They take the key in the capture phase, before the page's own handlers.

**The list.** A quiet keyboard button in the top bar, between the memory gauge and the gear (`GridKeys` with `groups`, `wide`, `fixed`: a 380px `panel` under the bar at the window's right edge, scrolling inside), and `?`. It shows «Everywhere», then what the surfaces on screen declared with `useKeyGroups` (Explore, the editor's four groups, the table while a data grid is there), then «Go to» with the letters. One button a page: the editor, which has no top bar, opens the same list from its canvas button; a page with neither (the designers) opens it at the window's corner on `?`. It appears without motion from the keyboard (`pop` with `:css`), Esc closes it and gives the focus back to the button, or to where it was.

**Rows of tabs** (`plugins/roving.ts`, `v-roving`). A row of tabs is a `tablist` of `tab`s, a choice among a few (a filter, a period, a direction) a `radiogroup` of `radio`s: one tab stop on the chosen item, ← → along it going round (↑ ↓ too with `.vertical`), Home and End. In a radio group the arrow chooses, by the item's own click; on a row of tabs it moves the focus and Enter or Space chooses, so that walking past a section loads nothing. `.main` marks the row `,` and `.` walk: the sections of Administration, Table and Chart in the editor and the Viewer, the status filter of Runs, the kind filter of Explore, a data API's tabs, the direction in Lineage, the sessions filter in Audit. The look is untouched; a segment inside a group that clips its corners draws its focus ring inside.

**Explore** (`exploreList.keyCommand`): `/` the filter, ↑ ↓ the rows, Home and End (Ctrl/⌘+↑ ↓) the first and the last, Enter opens, Backspace or Alt+↑ the parent folder, F2 or `r` renames, Shift+F10, the Menu key or `m` the row's commands, Del (Ctrl/⌘+Backspace) the delete dialog, `h` a flow's run history, `n` the «New» menu.

**The Viewer** (declared with `useKeyGroups` in `pages/viewer.vue` and, for the table, by `GridKeys` with `arrange`): the list of fields is one tab stop, ↑ ↓ along it (Home and End, Ctrl/⌘+↑ ↓), `r` (or Enter, Space) puts the field in Rows, `c` in Columns, `m` in Measures, `f` starts a filter on it, `p` puts it on the chart (a number as the value, anything else on the axis), Del (Ctrl/⌘+Backspace) takes it off every area; `/` focuses the fields' filter (`data-page-search`). Each area is one tab stop on its chips: the arrows along them (↑ ↓ in Rows, ← → elsewhere), Shift with the arrow moves the chip, `r` `c` `m` send it to another area, Del (Ctrl/⌘+Backspace) removes it; a measure's function is a Select, the next tab stop. In a table of rows as they are Shift+← → move the active cell's column, the focus with it, and Del (Ctrl/⌘+Backspace) on a column's name removes it. Every change is said once in a polite live region («canale in Rows, 2 of 3»).

**Every shortcut has a way on a Mac and on a laptop keyboard without function keys.** A Mac has no Home, End, Page, Del nor Menu key and its function keys ask for Fn; a laptop's are often its media keys. So an action bound to F2, Shift+F10, Home, End or Del also has a letter or an arrow (`r`, `m`, Ctrl/⌘+↑ ↓, ⌘+⌫), shown beside the first on a PC and alone on a Mac. Keys are written by one function (`keyNames(platformIsMac())`): ⌘ ⌥ ⇧ ⌫ ↩ joined without a plus on a Mac, words joined by `+` elsewhere. Symbols are read from `event.key`, never from the physical key (`?` is Shift+' on an Italian keyboard). Never Alt with a letter (on a Mac it types a character; Alt+N for the toasts is the exception, and stays out of fields), Ctrl/⌘+K for the palette only, never ⌘+←/→, ⌘+, or ⌘+. nor the browser's own (⌘/Ctrl+H, L, N, R, T, W), never three modifiers, never the number pad. Alt+arrows walk the canvas only, where there is no text.

### Dialogs
All modal dialogs share one skeleton: a fixed `--scrim` backdrop with a 2px blur at z-index 2000, and a `panel` card with 1px `border`, 14px radius, `--shadow-2`, 18px 20px padding, 380 to 520px wide by content, always `min(<width>, calc(100vw - 32px))`, scrolling internally past `100vh - 32px`. It enters and leaves with the `dlg` transition, from the side of the button that asked for it (see Motion). Header: an `<h3>` with icon on the left and an `X` mini button on the right; footer: actions right-aligned, 8px apart, primary last. Every dialog is `role="dialog"` and wires `useDialogA11y`: focus lands on the card (so the title is announced, and `[role="dialog"]:focus` draws no ring), Tab is trapped, Esc closes from anywhere, and focus returns to the opener.

### Toasts (`ToastHost.vue`)
Bottom-right stack (18px inset, 380px max, z-index 3000, `aria-live="polite"`), one for the whole app, five at most: a fact a surface already shows (the cache cap, which the node, the preview's summary and the panel say) is not a toast. `panel` cards with 10px radius and `--shadow-2`, a 45 to 50% alpha border in the outcome colour, a coloured icon, 13px message, up to two actions, a bare close button. A toast stays 3.5s, a warning 5s, one with an action 6s, an error until it is closed; a thread shows the time left, which stands still under the pointer, with the keyboard's focus in it and while the tab is hidden (under reduced motion, a count of seconds). Three or more pile up and fan out under the hand. Enter from the right edge (`translateX(100%)`, `--dur-3`, `--ease-out`) and leave through it in `--dur-2`; under reduced motion they only fade. A click dismisses, as does a swipe to the right; Alt+N or F8 reaches the newest, Esc closes it.

### Guided tour (`components/tour/TourHost.vue`, the machine in `composables/useTour.ts`)
A walk through the app on the objects of the «Sample» folder, offered only to a person who sees that folder (no folder, no tour and no menu entry). One host in `app.vue`, because the editor and the other full-screen pages have no shell. It is not modal: the app under it stays clickable and its own keys go on working, and while a dialog or a menu of the app is open the tour is not drawn at all (a menu under the spotlight would be dimmed by it). A step is a `panel` card (1px `border`, 14px radius, `--shadow-2`, 360px wide, z-index 1800) with a label-caps «n of N», a 15px/600 title, a 13px text and Skip / Back / Next at the foot; the focus goes to the card at every step unless the person has put it somewhere of their own, and then a hidden `aria-live` line announces the step instead; the card is `role="dialog"` with its title and text as name and description. When the tour ends the focus goes back where it was, or to the gear. The anchor is drawn with a spotlight: a 2px `accent` ring in `--radius` with `--scrim` laid over the rest of the window as its outer shadow, `pointer-events: none`. Anchors are `data-tour="…"` attributes, never class selectors; a step lists its anchors best first and is shown beside the first the page has. The card sits below the anchor, else above, else beside it, else in the window's corner; a step whose anchor has not come in six seconds stands as a card at the centre, and an optional one leaves the plan after 1.5, so «n of N» never jumps a number. The spotlight and the card glide to the next place over `--dur-3` on `--ease-out`; under reduced motion they jump. Right arrow or Enter go on and left arrow goes back, once the step is on screen and never on a key held down. Esc leaves, and so does a page the person reaches by themselves: the step is remembered and the settings menu offers to resume; only «Skip tour» says never again. What was seen, skipped or left half way lives in the browser (`localStorage`), never in the database.

### Flow nodes and edges
A node is a `panel` card (min 160px, 10px radius, 1px `border`, 3px category left edge, `--shadow-1`, `--shadow-2` on hover) with a 600-weight title row (icon plus name, `--sheen` highlight, soft bottom rule) and a 13px body. Selection recolours the border to the node's category and adds the selected-node glow. Data edges are 1.6px `edge` strokes, drawn whole, that turn `accent` on hover or selection; sequence edges are violet, dashed and still (the two are told apart by the dash as well as the colour). A data edge runs its dashes only where the engine is working: the edges that lead to the node whose preview is being computed (both sides of a join), and every data edge while a run of the flow started in the editor is followed. At rest an edge is still, unless its source node's result is in the step cache: then the dots of `edge-cached` are drawn on it, travelling for a few turns when they appear (see Motion). Nothing moves under reduced motion. No `overflow: hidden` on nodes: handles must overhang the border.

**Adding a step** follows one rule whatever the gesture (the right-click ring by mouse or keyboard, «+ Operation», a palette drop on a node or an edge): a node that feeds one node takes the step between the two, the child keeping the input it was reached on, and what follows slides on; a node that feeds nothing takes it at its end; a node that forks already, or Shift, gets one more branch (placed under the others). The new node stands beside its parent, clear of its right edge, never on the node clicked; a drop on an edge goes into that edge (the edge and the node under a dragged item light in `accent`), a drop on the empty canvas stays a free node. «+ Operation» opens the ring beside the node instead of choosing a transformation itself. A value picked in a column's profile (Filter to this value, Exclude, Fill nulls) follows the same rule. A step not configured yet shows its input's rows under one `muted` line saying so, when the page already holds them, and asks the engine nothing for it.

**The view at opening**: a flow that fits at 0.6 or more is fitted whole (never above 1); a longer one opens at 0.6 on its end (its Output nodes, left of the minimap) and the rest is in the minimap. The Controls' fit button always shows everything.

**The canvas keyboard**: the panel and the preview follow the canvas' selection when it is one node, however it was made (a click, Enter on a focused node). Alt+←/→ walk to the step before and after, Alt+↑/↓ between sibling branches; a bare arrow moves nothing (Vue Flow's nudge dirtied flows), Shift+arrow moves the node; Ctrl/⌘+Enter is Run. `m` opens the ring of steps beside the selected node, as Shift+F10 and the Menu key do; `c` lists where it may be linked; Enter goes into it and Esc comes back; Delete removes it, Shift+Delete removes it and joins its neighbours. Every key that works in the editor is listed, in groups, by the keyboard button in the canvas' top right corner (`GridKeys` with `groups`, the same button and panel as the data grid's; `pop` transition, Esc gives the focus back to the button) and by «?»: the app's one list (see Keyboard), opened here, since the editor has no top bar. The Controls' buttons are drawn with lucide icons and each has a name and a title.

### Loading: skeletons
Loading is shown with `.sk` bars (`panel-2`, 4px radius, 12px high, a `--shimmer` sweep every 1.1s), usually through `SkeletonRows` (rows of three bars at varied widths, `aria-busy="true"`). A skeleton is for a wait one notices: it fades in only after 120ms, and one that has shown stays for the end of that fade, 80ms more at most (`skeletonPad` in `composables/useSkeleton.ts`). What the tab has already read is shown instead of a skeleton. The sweep stops under `prefers-reduced-motion: reduce`. Spinners are for in-button busy states, not for page loads.

### Charts
ECharts panels take their chrome (axes, labels, borders, tooltip surfaces, success / danger / accent / violet) from `composables/useChartTheme.ts`, which resolves the live tokens and re-resolves on theme change. Data series colours are encoding and stay in the component. A dashboard's chart goes from the old values to the new with its value axis in the same frames (`composables/dashboardMorph.ts`), never by ECharts' own transition, which would show a bar against a scale it was not drawn on; nothing moves after a click on a chart, in the designer or with reduced motion.

### Icons
`lucide-vue-next` only, stroke icons inheriting `currentColor`. Sizes by context: 18px in page headlines; 15 to 16px in primary buttons, nav and field affordances; 13 to 14px (the default) in buttons, rows, options and toasts; 11 to 12px in dense meta lines and tags. Icon-only buttons carry an `aria-label` and a `title`.

### Signature: the ordering field (`components/ui/OrderingField.vue`)
The one authored motion moment, used behind the sign-in card only. A single decorative `<canvas>` (`aria-hidden`) draws one ideal table drifting right at 13px/s: on the left, values are scattered, tilted, of mixed size and written dirty (`' 1.204,50'`, `n/a`, `3,1E2`); crossing the centre band they settle into right-aligned cells as their clean form, row rules fade in where there is order, and a few settled values light in `accent` or `accent-2`. Set in the mono stack, coloured from `--text`, `--accent`, `--accent-2` read at runtime (it follows every theme and repaints on `data-theme` change). It renders at 30fps, caps device pixel ratio at 2, stops when the tab is hidden, leaves a measured quiet zone behind the card so nothing moves behind someone typing, and under `prefers-reduced-motion` shows the same picture, still. The card above it enters once (620ms, `cubic-bezier(0.16, 1, 0.3, 1)`, 10px rise) and the field fades in over 1100ms, both only under `prefers-reduced-motion: no-preference`.

## Do's and Don'ts

### Do:
- **Do** name roles: `var(--panel)`, `var(--control-border)`, `var(--on-accent)`. Check any new surface in all four themes; two of them have a light accent.
- **Do** outline every typeable or pickable control with `--control-border` and keep it at 3:1 against its surroundings.
- **Do** keep one `<h1>` per page, 19px / 700, with an 18px lucide icon before it and a muted count after it where the page is a list.
- **Do** use the shared list-page stylesheet (`~/assets/listpage.css`) for any new catalog-style page, with `SkeletonRows` while loading and `skeletonPad` so a skeleton that has shown does not blink.
- **Do** use `components/ui/Select.vue` for option lists; let it add its own search above 8 options.
- **Do** build modal dialogs on the shared skeleton and `useDialogA11y` (focus on the card, Tab trapped, Esc closes, focus returned).
- **Do** make an on/off a switch (`<input type="checkbox" role="switch">`) and leave a choice in a set a checkbox; the role alone styles it.
- **Do** give buttons a `:focus-visible` outline of `2px solid var(--accent)` at 2px offset, and give every icon-only button an `aria-label`.
- **Do** set SQL, expressions, identifiers, cron strings and logs in the mono stack.
- **Do** put every visible string through `$t`. English is the base locale and the fallback for `it`, `fr`, `de`, `es`. Each locale has a hand-written base catalog (`<locale>.ts`: nav, settings, sign-in) and a `<locale>.gen.ts` catalog produced by the i18n sweep, namespaced per component or page. In a new component, import `useI18n` explicitly.
- **Do** gate any new animation behind `prefers-reduced-motion` and leave a meaningful still state, as the skeleton and the ordering field do.
- **Do** add a key to its surface's list (`useKeyGroups` in the component whose handler takes it) when a handler learns it, and only keys that work.
- **Do** give every shortcut a way on a Mac and on a laptop keyboard without function keys: a letter or an arrow beside F2, Shift+F10, Home, End and Del, and write keys through `keyNames` so a Mac reads ⌘ ⌥ ⇧ ⌫ ↩.
- **Do** make a row of tabs a `tablist` and a choice among a few a `radiogroup`, with `v-roving`; mark the page's main one `.main`.
- **Do** resolve tokens at runtime (and re-resolve on `data-theme` change) for anything drawn outside CSS: canvas, ECharts.
- **Do** widen small targets under `@media (pointer: coarse)`, not under a width breakpoint.

### Don't:
- **Don't** write a hex or an `rgba()` of the dark accent in component CSS; it will be wrong in three themes.
- **Don't** put `#fff` on the accent; use `--on-accent`.
- **Don't** use `--grad-accent` for anything but the primary action.
- **Don't** use `--border` on a field or `--control-border` on a card.
- **Don't** add a shadow to a surface that sits in the page flow.
- **Don't** wrap a page's action bar onto a second line to fit a new control; protect the button label instead.
- **Don't** replace the scrolling top-bar nav with a hamburger as an "adaptation"; that is a redesign.
- **Don't** set `overflow: hidden` on a flow node; the handles overhang by design.
- **Don't** animate an edge that is not carrying work, or put a CSS transition on a Vue Flow node wrapper's `transform`.
- **Don't** bind Ctrl, ⌘ or Alt with a letter (the palette's Ctrl/⌘+K, the toasts' Alt+N and undo apart), nor Alt+←/→, Ctrl+Tab, Ctrl/Alt+digits, `[` `]` or a key that needs AltGr on an Italian keyboard; and never act on a key while the person types.
- **Don't** keep a second list of a surface's keys: the list is declared once, where the handler is.
- **Don't** style a switch locally (a `.switch` class, a knob element, another size): one look, from the role, in `main.css`.
- **Don't** signal an outcome with colour alone; pair `accent-2` or `danger` with an icon and words.
- **Don't** load fonts or icons from a CDN at runtime; the font is one self-hosted woff2 and icons are lucide components.
- **Don't** reuse the ordering field, or add an ambient animation that is on by itself, inside the working app. The product has one authored motion moment and it is before sign-in; the only ambient motion after it is the finishes' drifting reflections, which a person turns on (Finishes, above). The mark's reveal is not ambient: about 0.6s, once, on a full load of the page and never on a change of page (`BrandMark.vue`, `brand/BRAND.md`). It blocks nothing. Besides it and feedback, the only things that move in the app are the ones that arrive: an overlay, a page, what was loading (Motion, above).
- **Don't** flash a skeleton: never show one before 120ms of waiting, and never use a full-page spinner where a skeleton fits.
