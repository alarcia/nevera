package main

import (
	"bytes"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// A category says whether it needs the cold, and has a place in the cold and
// one out of it; the add dialog gets both and picks by "Ya está abierto".
func TestCold(t *testing.T) {
	app := testApp(t)
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	if err := devSeed(app, now); err != nil {
		t.Fatal(err)
	}
	dairy, meat, preserve := typeNamed(t, app, "Lácteo"), typeNamed(t, app, "Carne"), typeNamed(t, app, "Conserva")
	top, mid, shelf := compNamed(t, app, "Balda alta"), compNamed(t, app, "Balda media"), compNamed(t, app, "Estante medio")
	form := func(cold, comp, warm string) url.Values {
		return url.Values{"label": {"Lácteo"}, "shape": {"brick"}, "skin": {"milk"}, "size": {"m"}, "cold": {cold}, "compartment": {comp}, "warmCompartment": {warm}}
	}
	recs := func(typeID string) (names []string) {
		t.Helper()
		_, comps, err := layoutOrder(app)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range comps {
			if slices.Contains(c.GetStringSlice("types"), typeID) {
				names = append(names, c.GetString("name"))
			}
		}
		return names
	}

	// A UHT brick: in the pantry until opened, then in the fridge. Each place
	// only touches its own group: preserves kept the fridge door when the
	// pantry shelf was set for them.
	if err := saveType(app, dairy.Id, form("opened", top.Id, shelf.Id)); err != nil {
		t.Fatal(err)
	}
	if got := recs(dairy.Id); !slices.Equal(got, []string{"Balda alta", "Estante medio"}) {
		t.Errorf("dairy recommended in %v", got)
	}
	if got := recs(preserve.Id); !slices.Equal(got, []string{"Puerta media", "Estante medio"}) {
		t.Errorf("preserves recommended in %v", got)
	}

	// The dialog gets both suggestions per category. Minced meat has no place
	// out of the cold: it never lands in the pantry, opened or not.
	a, err := addPage(app, now)
	if err != nil {
		t.Fatal(err)
	}
	if s := a.Data.Suggest[dairy.Id]; s.Cold.Comp != top.Id || s.Warm.Comp != shelf.Id || s.Warm.Why != "Es el sitio pensado para lácteo." {
		t.Errorf("dairy suggestions %+v", s)
	}
	if s := a.Data.Suggest[meat.Id]; s.Cold.Comp != compNamed(t, app, "Balda baja").Id || s.Warm != s.Cold {
		t.Errorf("meat suggestions %+v", s)
	}
	if i := slices.IndexFunc(a.Data.Types, func(o typeOpt) bool { return o.ID == dairy.Id }); i < 0 || a.Data.Types[i].Cold != "opened" {
		t.Error("the dialog does not know dairy needs the cold once opened")
	}

	// A place from the wrong group, or a bad value, stores nothing.
	for name, f := range map[string]url.Values{
		"pantry as cold": form("opened", shelf.Id, ""),
		"fridge as warm": form("opened", top.Id, mid.Id),
		"bad cold":       form("sometimes", top.Id, ""),
	} {
		if err := saveType(app, dairy.Id, f); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if got := recs(dairy.Id); !slices.Equal(got, []string{"Balda alta", "Estante medio"}) {
		t.Errorf("a failed save moved dairy to %v", got)
	}

	// "Siempre" keeps only the place in the cold, "no necesita" only the other.
	if err := saveType(app, dairy.Id, form("always", mid.Id, shelf.Id)); err != nil {
		t.Fatal(err)
	}
	if got := recs(dairy.Id); !slices.Equal(got, []string{"Balda media"}) {
		t.Errorf("always: dairy recommended in %v", got)
	}
	if err := saveType(app, dairy.Id, form("never", mid.Id, shelf.Id)); err != nil {
		t.Fatal(err)
	}
	if got := recs(dairy.Id); !slices.Equal(got, []string{"Estante medio"}) {
		t.Errorf("never: dairy recommended in %v", got)
	}

	// Admin: a dropdown per group, compartments named with their unit, the one
	// the category does not need hidden.
	v, err := adminPage(app)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.O.ColdComps) != 8 || len(v.O.WarmComps) != 4 || v.O.ColdComps[0].Label != "Nevera · Balda alta" || v.O.WarmComps[1].Label != "Despensa · Estante medio" {
		t.Errorf("compartment groups: %+v / %+v", v.O.ColdComps, v.O.WarmComps)
	}
	at := v.typeByID(dairy.Id)
	if at.Cold != "never" || at.CompCold != "" || at.CompWarm != shelf.Id || at.CompName != "Despensa · Estante medio" || at.ColdName != "no necesita" {
		t.Errorf("dairy card: %+v", at)
	}
	var buf bytes.Buffer
	if err := adminTpl.ExecuteTemplate(&buf, "typecard", at); err != nil {
		t.Fatal(err)
	}
	card := buf.String()
	for _, want := range []string{`data-need="always opened" hidden`, `data-need="opened never">`, `name="warmCompartment" value="` + shelf.Id + `" class="sr" checked`, `name="cold" value="never" class="sr" checked`, ">Frío<"} {
		if !strings.Contains(card, want) {
			t.Errorf("dairy card lacks %q", want)
		}
	}

	// A product may need the cold more (or less) than its category.
	milk, err := app.FindFirstRecordByFilter("products", "name = 'Leche entera'")
	if err != nil {
		t.Fatal(err)
	}
	if err := saveProduct(app, milk.Id, url.Values{"name": {"Leche entera"}, "type": {dairy.Id}, "cold": {"always"}}); err != nil {
		t.Fatal(err)
	}
	a, _ = addPage(app, now)
	if i := slices.IndexFunc(a.Data.Products, func(o productOpt) bool { return o.ID == milk.Id }); i < 0 || a.Data.Products[i].Cold != "always" {
		t.Error("the dialog does not get the product's own cold")
	}
	v, _ = adminPage(app)
	if p := v.productByID(milk.Id); p.Cold != "always" || p.ColdDD().Opts[0].Label != "como la categoría (no necesita)" {
		t.Errorf("milk card: cold %q, first option %q", p.Cold, p.ColdDD().Opts[0].Label)
	}
	if err := saveProduct(app, milk.Id, url.Values{"name": {"Leche entera"}, "type": {dairy.Id}, "cold": {"hot"}}); err == nil {
		t.Error("a bad cold value must be refused")
	}
}
