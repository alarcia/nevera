package main

import (
	"bytes"
	"html/template"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

func testApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.ResetBootstrapState() })
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestPages(t *testing.T) {
	app := testApp(t)
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	if err := devSeed(app, now); err != nil {
		t.Fatal(err)
	}
	if err := devSeed(app, now); err == nil {
		t.Fatal("devSeed must refuse a database that already has products")
	}

	f, err := fridgePage(app, now, "")
	if err != nil {
		t.Fatal(err)
	}
	// Seeded layout: three shelves, then the two drawers sharing one row.
	if len(f.Body) != 4 || len(f.Body[3].Comps) != 2 || len(f.Door) != 4 || !f.Door[2].Gap {
		t.Fatalf("unexpected layout: %d body rows, %d door rows", len(f.Body), len(f.Door))
	}

	var buf bytes.Buffer
	if err := fridgeTpl.ExecuteTemplate(&buf, "base", page{T: ui, Title: "t", Fridge: f}); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{`href="/c/`, `style="--h:`, `class="it k-`, "Balda alta", "PUERTA", "Mostrar puerta", `id="door-toggle"`} {
		if !strings.Contains(html, want) {
			t.Errorf("fridge page lacks %q", want)
		}
	}

	// A compartment page lists its items with a text urgency label.
	var id string
	for _, r := range f.Body {
		for _, c := range r.Comps {
			if c.Name == "Balda media" {
				id = c.ID
			}
		}
	}
	c, err := compartmentPage(app, id, now)
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := compTpl.ExecuteTemplate(&buf, "base", page{T: ui, Title: "t", Comp: c}); err != nil {
		t.Fatal(err)
	}
	html = buf.String()
	for _, want := range []string{"Leche entera", "<details", "URGENTE", "Caducado", "PRONTO", "Abierto 5 días"} {
		if !strings.Contains(html, want) {
			t.Errorf("compartment page lacks %q", want)
		}
	}

	// Move the milk to another compartment: it is still allowed, and gets a hint.
	other := f.Body[0].Comps[0].ID
	milk, err := app.FindFirstRecordByFilter("items", "product.name = 'Leche entera'")
	if err != nil {
		t.Fatal(err)
	}
	milk.Set("compartment", other)
	if err := app.Save(milk); err != nil {
		t.Fatal(err)
	}
	c, err = compartmentPage(app, other, now)
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := compTpl.ExecuteTemplate(&buf, "base", page{T: ui, Title: "t", Comp: c}); err != nil {
		t.Fatal(err)
	}
	if h := buf.String(); !strings.Contains(h, "Mejor en") || !strings.Contains(h, "Balda media") {
		t.Error("misplaced item must say where it fits better")
	}

	if _, err := compartmentPage(app, "nope", now); err != errNotFound {
		t.Errorf("unknown compartment: got %v, want errNotFound", err)
	}
}

// devSeed's invented pantry: a tab of its own at home and in the add dialog,
// it takes what is recommended there, and nothing else falls into it by accident.
func TestSecondUnit(t *testing.T) {
	app := testApp(t)
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	if err := devSeed(app, now); err != nil { // every fridge compartment holds something
		t.Fatal(err)
	}
	pantry, err := app.FindFirstRecordByFilter("units", "name = 'Despensa'")
	if err != nil {
		t.Fatal(err)
	}
	shelf, preserve := compNamed(t, app, "Estante medio"), typeNamed(t, app, "Conserva")
	render := func(tpl *template.Template, p page) string {
		t.Helper()
		var buf bytes.Buffer
		p.T = ui
		if err := tpl.ExecuteTemplate(&buf, "base", p); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}

	// Home: the first unit by default, a tab per unit, any unit by id; no door
	// toggle where there is no door.
	f, err := fridgePage(app, now, "")
	if err != nil || f.Unit != "Nevera" || len(f.Units) != 2 || !f.Units[0].Current || f.Units[1].ID != pantry.Id {
		t.Fatalf("default unit: %+v %v", f, err)
	}
	if html := render(fridgeTpl, page{Fridge: f}); !strings.Contains(html, `aria-current="page">Nevera</a>`) || !strings.Contains(html, `href="/?u=`+pantry.Id+`">Despensa</a>`) {
		t.Error("the home screen lacks its unit tabs")
	}
	f, err = fridgePage(app, now, pantry.Id)
	if err != nil || f.Unit != "Despensa" || len(f.Body) != 3 || len(f.Body[2].Comps) != 2 || f.Door != nil || !f.Units[1].Current {
		t.Fatalf("pantry page: %+v %v", f, err)
	}
	if html := render(fridgeTpl, page{Fridge: f}); strings.Contains(html, "door-toggle") || strings.Contains(html, "door-wrap") {
		t.Error("a pantry has no door to show")
	}
	if _, err := fridgePage(app, now, "nope"); err != errNotFound {
		t.Errorf("unknown unit: got %v, want errNotFound", err)
	}

	// Add dialog: a mini-map per unit, the first one shown; preserves are
	// suggested in the pantry...
	a, err := addPage(app, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Units) != 2 || a.Units[1].ID != pantry.Id || a.Units[1].Door != nil {
		t.Fatalf("mini-map units: %+v", a.Units)
	}
	if html := render(fridgeTpl, page{Fridge: f, Add: a}); strings.Count(html, `class="unit-tab" data-unit=`) != 2 || !strings.Contains(html, `class="minimap" data-unit="`+pantry.Id+`" hidden`) {
		t.Error("the dialog lacks a tab per unit, or shows the pantry first")
	}
	if s := a.Data.Suggest[preserve.Id].Warm; s.Comp != shelf.Id || s.Why != "Es el sitio pensado para conserva." {
		t.Errorf("preserves suggested in %+v, want the pantry shelf", s)
	}
	// ...but a category recommended nowhere stays in the first unit, although
	// the pantry's empty baskets have more room.
	id, err := createType(app, url.Values{"label": {"Varios"}, "shape": {"jar"}, "size": {"m"}})
	if err != nil {
		t.Fatal(err)
	}
	a, _ = addPage(app, now)
	if c, err := app.FindRecordById("compartments", a.Data.Suggest[id].Cold.Comp); err != nil || c.GetString("unit") == pantry.Id {
		t.Errorf("an unplaced category went to %v (%v), want a fridge compartment", c, err)
	}

	// A pantry compartment opens and goes back to its unit; a misplaced item
	// names the unit of its better place.
	c, err := compartmentPage(app, shelf.Id, now)
	if err != nil || c.Unit != pantry.Id || c.UnitName != "Despensa" || len(c.Items) != 4 || c.Items[0].Misplaced {
		t.Fatalf("pantry shelf: %+v %v", c, err)
	}
	if html := render(compTpl, page{Comp: c}); !strings.Contains(html, `href="/?u=`+pantry.Id+`">← Despensa</a>`) {
		t.Error("the back link must return to the pantry")
	}
	pickles, err := app.FindFirstRecordByFilter("items", "product.name = 'Pepinillos'")
	if err != nil {
		t.Fatal(err)
	}
	// Closed pickles are better in the pantry; opened, in the fridge door.
	top := compNamed(t, app, "Balda alta")
	best := func() string {
		t.Helper()
		if err := app.Save(pickles); err != nil {
			t.Fatal(err)
		}
		c, err := compartmentPage(app, pickles.GetString("compartment"), now)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(c.Items, func(it itemView) bool { return it.Name == "Pepinillos" })
		if i < 0 {
			t.Fatal("the pickles are not where they were put")
		}
		return c.Items[i].Best
	}
	pickles.Set("compartment", top.Id)
	if b := best(); b != "Despensa · Estante medio" {
		t.Errorf("closed pickles better in %q, want Despensa · Estante medio", b)
	}
	pickles.Set("openedAt", now)
	if b := best(); b != "Nevera · Puerta media" {
		t.Errorf("opened pickles better in %q, want Nevera · Puerta media", b)
	}
	// In either of its places it is where it should be.
	pickles.Set("compartment", compNamed(t, app, "Puerta media").Id)
	if b := best(); b != "" {
		t.Errorf("pickles in the fridge door: better in %q, want nothing", b)
	}
}
