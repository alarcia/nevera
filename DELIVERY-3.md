# Delivery 3: several storage units and the layout editor

Handoff note, written at the end of a long session (2026-11-16) so a fresh session can start delivery 3 without the earlier conversation. Delete it when delivery 3 ships.

## Status (2026-11-22)

- **Steps 1 and 2 of section 4 are done** in the working tree, not committed. Every compartment is read in one order (`layoutOrder`: unit `sort`, then `row`, `sort`), used by the suggestions, "mejor en" and the admin's suggested shelf. `loadStock(app, now, unitID)`, home `/?u=<id>` with a tab per unit (links), no door toggle where there are no door compartments, a mini-map tab per unit in the add dialog (the suggestion brings its unit forward until the user picks), the back link names the unit (`← Despensa`), redirect after saving `/?u=…&added=…`. A suggestion that falls back to "least full" stays in the unit of the recommended compartment, or the first unit. `devseed` adds an invented "Despensa" that takes preserves. Test: `TestSecondUnit`.
- **New owner request (open, decide with the owner before building):** a "needs cold" attribute per category, with product override like the other settings: always (minced meat), once opened (a UHT milk brick waits closed in the pantry; opened it goes to the fridge), never. Fridge and freezer are cold, pantry units are not. Proposed: each category gets two suggested places (in the cold, out of the cold) and the attribute plus the add dialog's "Ya está abierto" switch choose between them. The owner keeps unopened bottles on the kitchen floor: a pantry-kind unit with one compartment (tried: unit "Cocina", compartment "Suelo").

## 0. Before touching anything

- Read `AGENTS.md` (hard rules), `PROJECT.md` (product brief; its "Future-proofing for freezer and pantry" paragraph is where this delivery comes from) and this file.
- Run `git status`. When this was written, deliveries 1 and 2 plus two rounds of owner feedback on the admin screen were in the working tree, **uncommitted**. The owner commits and pushes (pushing to `main` deploys to a Raspberry Pi). The agent never commits, pushes or touches git history.
- The owner talks in Spanish. UI copy is Spanish and lives only in `strings.go`; code, comments, docs and commits are English. Keep replies short, ask **one question at a time and then stop**, and when a request is big and something is unclear, stop and clarify before changing code.
- The owner reviews in rounds (Brave on a Mac, and a phone) and sends feedback after trying a build. Expect a round after this delivery. The alerts screen (screen 4 in `PROJECT.md`) stays last.

## 1. What the owner asked for

In their words, translated, plus what is already decided:

- **More units than the fridge.** Names like *armario*, *despensa*, *especias*.
- **Limits.** A unit has at most **7 rows**. A **new** unit has at most **4 columns per row**. (Open: do the same limits apply to the fridge and to its door? See section 5.)
- **A visual drag-and-drop editor** for the layout: create shelves and drawers and arrange them, max 7 rows.
- **The category decides the unit.** The put-away suggestion must say "fridge" or "pantry" from the product's category. Each category already has one suggested compartment in the admin ("Balda sugerida"); with several units that compartment can be in any unit.
- It belongs to the **admin screen** (header "admin" button, a full-screen dialog that never navigates or reloads). Exactly where inside it is open.
- Already decided in earlier rounds, and still valid:
  - Any product can go in any compartment; a recommendation is a hint, never a constraint.
  - Something with stored items cannot be deleted ("no me debería dejar borrar algo que haya guardado"). Everything should be editable instead ("todo se podrá editar si me equivoco").
  - No native `<select>` or number spinners, one pixel font, every tappable thing must look tappable without hover (it is used on a phone), a card is yellow only while it differs from what is saved, Escape never closes the admin, motion stays short. Details in section 7.

## 2. What exists today

Go + PocketBase 0.40.6 (SQLite), server-rendered `html/template` fragments, vanilla JS, one global `static/app.css` (+ `static/items.css` for the 3D sprites). No framework, no new dependency should be needed.

### Data model (`migrations/`)

- `units`: `name`, `kind` (`fridge` | `freezer` | `pantry`), `sort`.
- `compartments`: `unit` (required, `cascadeDelete`), `name`, `kind` (`shelf` | `drawer` | `door`), `types[]` (recommended types), `why`, `maxSize` (required), `capacity` (fill points, 0 = not tracked), `sort`, `row` (min 1), `height` (cm, 0 = default 20).
- `types` (label, `shelfLifeDays`, look and size defaults), `products`, `items` (an item points to a product and a compartment, both required).
- Conventions: PocketBase numbers are never null, so for `shelfLifeDays` **-1 = not set, 0 = same day**. `FindRecordsByFilter(..., 0, 0)` returns everything. A required relation blocks deleting what it points to (items block deleting a compartment, products block deleting a type).
- Latest migration: `1794700803_life_unset.go`; the next is `1794700804_...`. Never edit a migration that has been deployed. Automigrate only writes files for dashboard requests, not for Go migrations.
- Seed: one unit "Nevera" (3 shelves, 2 drawers sharing row 4, 3 door shelves), see `migrations/1794700800_init.go` and `1794700801_layout.go`. `go run . devseed` fills an empty local DB with invented products.

### How the layout works today (`view.go`)

- Compartments of a unit that share the same `row` sit side by side, ordered by `sort` (two drawers). A compartment alone in its row is full width. `groupRows` builds `rowView`s.
- A row's height is the largest `height` (cm) of its compartments, and the cutaway is drawn to scale (`.row{flex:var(--h)}`).
- Compartments of kind `door` go to a second column; `withGap` keeps both columns on the same scale. The door column is shown or hidden with a checkbox and animates (`.door-wrap` in `static/app.css`).
- The same `rowView`s feed the home cutaway (`templates/fridge.html`) and the mini-map of the add dialog (`templates/base.html`, template `mmzone`).

### Everything that assumes one fridge (this is the work)

- `view.go: loadStock` takes the first unit by `sort` (limit 1) and its items. `fridgePage`, `compartmentPage` and `addPage` all go through it.
- `view.go: compartmentPage` only finds compartments of that first unit; one in another unit would 404.
- `add.go: addPage` builds the mini-map (`Body`, `Door`) and the put-away suggestions (`compFit`, `Suggest`) from the first unit only.
- `view.go: stock.typeFor` (first recommended compartment per type, used for the "mejor en X" hint) only knows the loaded unit.
- `admin.go: recommend` and `adminPage` read all compartments ordered by `row, sort` with no unit in the ordering or in the labels. With two units "first recommended" would depend on row numbers, and names like "Balda 1" would be ambiguous in the dropdowns.
- `POST /items` redirects to `/?added=<compartment id>` and `static/add.js` looks for `.zone[href="/c/<id>"]` on the page, so it breaks when the compartment is in another unit. "Guardar y añadir otro" does the same redirect when the dialog closes.
- `templates/fridge.html` and `strings.go` use fridge words: the door toggle ("Mostrar/Ocultar puerta"), `FridgeLabel`, `Back` ("← Volver a la nevera"), `Door`, `Hint`.
- Seed and `devseed.go` only know the one unit.

### Pieces to reuse (the admin screen was built to be extended)

- Server (`main.go`, `admin.go`): the `post()` helper (same-origin check + form parsing), `adminErr` (maps `sql.ErrNoRows` to 404 and `errHasItems` to a 409 with a Spanish message), `adminFragments` (renders several templates in order; creating answers with the new card plus a fresh blank one that replaces the form used). Business rules are plain functions over `core.App` (`saveType`, `createType`, `recommend`, `deleteProduct`, ...), tested without HTTP via `testApp(t)` and `devSeed`.
- Front (`static/admin.js`): `armed()` (two-step destructive buttons, a double click is ignored), `state/baseline/check` (unsaved detection by comparing a form snapshot, so undoing a change clears the yellow), `syncOpts` (a card carries a `<template class="adm-opt">` the others copy), the `.dd` dropdown (a radio group inside `<details>`) and the `.adm-num` days stepper, the shared look picker dialog, the search box, the tabs (`data-tab` / `data-pane`).
- CSS: `.adm-card`, `.adm-new`, `.adm-fields`, `.adm-save`, `.dd*`, `.adm-num*`, the type scale `--fs-s/m/l/xl`, the sprite fit rule (`.stage .it, .pv .it, ...` in `static/items.css`, with `--e` and `--lift` per shape checked by `shapes_test.go`).

## 3. Proposed design (my recommendation; confirm the forks in section 5)

### Backend

- `loadStock(app, now, unitID)` (empty id = first unit) plus a helper that lists units. `compartmentPage` loads the unit the compartment belongs to.
- `addPage` loads every unit, ordered by `sort`. `Suggest` and `compFit` cover all compartments, ordered by unit `sort`, then `row, sort`. The suggestion keeps today's rule (first recommended compartment that is not full) and records its unit. If a type has no recommendation anywhere, fall back to the **first unit's** least full compartment, never to the pantry by accident.
- `typeFor` becomes global (all units) so "mejor en X" can say "Nevera · Balda media".
- Redirect after saving carries the unit: `/?u=<unit id>&added=<compartment id>`. Home is `/` (first unit) or `/?u=<id>`; no new route is needed.
- `hasDoor(kind)`: true for `fridge` and `freezer`. Pantry units have no door column and no door toggle, and `door` is not offered as a compartment kind there.
- Limits as constants (`maxRows = 7`, `maxCols = 4`) enforced **server-side**; the UI disables the add buttons at the limit.
- New compartments get defaults by kind, from the seed: shelf = `maxSize xl`, capacity 48, height 20; drawer = `l`, 24, 18; door = `m`, 12, 12 (`maxSize` is required).

### Home, compartment page, add dialog

- Home: a unit switcher in `.fridge-head`, shown only when there is more than one unit, replacing the plain unit title. The cutaway look stays; the door toggle only appears for units with a door. The viewport-height lock (`body.fit`) must keep working.
- Compartment page: the back link returns to its unit.
- Add dialog, step 3: tabs per unit inside the mini-map, with the suggested unit preselected (the radios already share `name="compartment"`, only one tab is visible at a time).
- Admin dropdowns that list compartments ("Balda sugerida" in category and product cards) show "Unit · Compartment".

### Admin: units and the editor

- A third tab, **Unidades**: the list of units (name, kind, counts) with create, rename and delete-when-empty; selecting a unit opens its editor. Same card style, same controls as the other tabs.
- The editor is a canvas that looks like the cutaway (reuse `.cabinet`, `.row`, `.zone` styles; rows drawn to scale from `height`): body rows, and a door column for fridge/freezer. Up to 7 rows, up to 4 tiles per row, equal widths.
- Interactions: tap a tile to select it and edit it in a panel (name, kind, height with the stepper, `maxSize`, `capacity`, `why`); add a row, add a tile to a row, remove a tile or an empty row (two-step `armed()` button); move a tile by arrow buttons (works everywhere, also for keyboard) **and** by drag and drop. Build the buttons first and put drag and drop on top, both calling the same "move" function. Use Pointer Events (HTML5 drag and drop does not work on touch), a drag handle with `touch-action: none` so scrolling still works, and a visible insertion marker.
- Recommended types stay edited from the category card (one suggested compartment per category) to avoid two places; the editor can show them read-only on the tile.
- Saving: one POST with the whole unit layout as JSON in a form field (so the existing `post()` helper works): `{rows: [[{id|null, name, kind, height, maxSize, capacity, why}, ...], ...]}`. `saveLayout` validates (names, kind allowed for the unit, row and column limits, size/height ranges) and applies everything in one transaction: create new tiles, update `row`/`sort`/fields, delete removed ones, renumber rows 1..n. A compartment that has items (including history) cannot be removed: answer 409 with a Spanish message that names it. Return the unit's fresh editor fragment.
- Unsaved changes: snapshot the editor state like the cards do (`baseline/check`), "Guardar" and "Descartar" buttons, and the existing "¿Salir sin guardar?" guard on "Volver".

### Strings (Spanish, in `strings.go`)

Needed copy, to be written when building: unit names and kinds, new unit, add row / add tile, limits reached ("Máximo 7 filas", "Máximo 4 columnas"), can't remove because things are stored there, save/discard, empty editor. Keep sentence case, no all-caps labels.

## 4. Suggested order of work

1. **Backend model, no UI change**: unit-aware `loadStock`, `compartmentPage`, `addPage`, global `typeFor`, ordered suggestions, unit in the redirect. Tests first (a second unit created in the test, a type recommended there, expect the suggestion to land in it; fallback stays in unit 1).
2. **Home + compartment page + add dialog** with the unit switcher and tabs. Add a second invented unit to `devseed.go` (dev only) to exercise it.
3. **Admin "Unidades" tab**: unit CRUD, "Unit · Compartment" labels in the dropdowns, `recommend` made unit-aware.
4. **Layout editor**: `saveLayout` with tests (limits, ordering, deletion blocked, rollback), then the buttons-only editor, then drag and drop.
5. Polish, mobile pass (360, 390, 1280 px wide), update `PROJECT.md` (sections 3 and 6) and this file's status.

## 5. Questions for the owner (one at a time, in Spanish, each with my default)

1. Do "7 rows" and "4 columns" apply to every unit including the fridge? Is the door its own column with up to 7 rows? *Default: yes to all; body up to 7 rows x 4 columns, door up to 7 rows x 1 column (fridge and freezer only).*
2. Where does the editor live? *Default: a third admin tab "Unidades".*
3. Unit kinds: keep `fridge | freezer | pantry` (armario, despensa and especias are all "pantry", the name is free text)? *Default: yes.* (Freezer months / "frozen on" and pantry quantities are out of scope here.)
4. Several units on the home screen: tabs above the cutaway, first unit by default? *Default: yes; pantry drawn with the same cutaway look, no door.*
5. Deleting: a compartment or a unit with stored items cannot be deleted; empty ones can. *Default: yes, the same rule as products.*
6. Expose `height` (cm) in the editor so rows are drawn to scale? *Default: yes, it already drives the cutaway.*
7. Add dialog: the mini-map shows the suggested unit with a way to switch unit. *Default: tabs, suggested unit first.*

## 6. Verifying a change

- `gofmt -l .`, `go vet ./...`, `go test ./...`, `node --check static/*.js` before saying anything is done.
- Follow `AGENTS.md` for running the app: a throwaway data dir (`--dir <tmp>`), `--http 127.0.0.1:8091`, a superuser created first (otherwise PocketBase opens an installer tab in the owner's browser), and stop the server before reporting. Nothing a test run does may be visible on the owner's desktop: no tabs, no windows.
- Looking at the real page: headless Brave/Chrome does not start in the agent sandbox. What worked is a small Swift `WKWebView` harness (compile with `swiftc -O`) with a fully transparent, click-through window, driven by step files (`js:`, `print:`, `wait:`, `snap:`), reading the PNGs with the image reader. It is WebKit, not Brave, so say that when reporting. If the Mac's display is asleep, the page reports `visibilityState: hidden` and transitions never finish; test the settled state. The source is not in this repository, so rebuild it if it is missing.
- Useful tricks: measure with `getBoundingClientRect` instead of judging by eye (a class collision was found that way); simulate hover by copying the stylesheet with `:hover` replaced by a class; helpers set on `window` are lost when the page reloads (closing the admin after a change reloads it); check 360, 390 and 1280 px wide.
- Test a migration on data written by the previous build: `git archive HEAD` into a temp dir, build, create data, then run the new binary's `migrate up` (and `down`).
- The page links assets as `/static/app.css?v=<hash>` (`assetVer` in `main.go`); the hash changes with any static file, and is how the owner can tell the new build is being served.

## 7. Pitfalls learned (read before writing CSS or JS)

- **One global `static/app.css`.** Class-name collisions bit three times (`.drawer`, `.more`, `.num`). Prefix admin-only classes with `adm-` and `grep` before naming.
- Author `display:*` beats the `[hidden]` attribute; the global `[hidden]{display:none!important}` is there for that.
- Do not wrap buttons or radios inside a `<label>` that labels something else (clicking the text activates the first control). Use `for=`, or `fieldset` + `legend`.
- Enter on a focused radio submits the form in Chrome; the `.dd` keydown handler stops it.
- The admin dialog uses `closedby="none"` plus a `cancel` handler (Escape must not discard edits); the look picker is a second dialog nested in it. Top-layer dialogs hide the global `.toast`, so use inline status lines.
- Type scale: use `var(--fs-s)`, `--fs-m`, `--fs-l`, `--fs-xl` (labels and notes 15px, text 20px, headings 26px, logo 30px), never a literal pixel size. The font (Jersey 15) has one weight and draws small; `font-synthesis: none` is set on purpose.
- Sprites must never leave their frame at any angle of their spin. New frames need `--F` (usable room) and `--S` (scale) like the existing ones; changing a shape's size needs new `--e`/`--lift` numbers (`shapes_test.go` says which).
- WebKit starts CSS transitions at page load (elements are first styled without the stylesheet). Do not depend on first-frame state.
- If a shell command is blocked by the sandbox's safety check although it deletes nothing (it happened with a Python heredoc whose text contained `form[`), make the change with the edit tools instead.

## 8. Definition of done

- A second unit can be created, edited and used end to end: it shows on the home screen, takes products from the add dialog (suggested by category), and its compartments open.
- The editor enforces 7 rows / 4 columns on the server and in the UI, saves atomically, refuses to remove a compartment that has items, and shows unsaved changes honestly.
- Works on a phone (touch drag or the buttons) and on desktop; nothing overflows at 360 px.
- Tests cover the unit-aware loaders, the suggestion across units, the layout validation and the delete rules; vet, gofmt and tests are green.
- `PROJECT.md` and this file are up to date; nothing is committed by the agent.
