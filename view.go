package main

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

// cutawayMax bounds how many 3D items are drawn per compartment in the
// cutaway (each one is ~10 DOM nodes); the rest are implied by the "+N".
const cutawayMax = 8

const defaultHeight = 20 // cm, when a compartment has none set

var errNotFound = errors.New("not found")

type slotView struct {
	Shape, Skin string
	Back        bool // every third item is pushed back for depth
}

type itemView struct {
	Name, Brand, Type, Quantity string
	Shape, Skin                 string
	LevelClass                  string // "u0".."u2" or "ok"
	LevelText                   string // text label: urgency never relies on colour alone
	Chip, ExpLong, OpenLabel    string
	HasPct                      bool
	Pct                         int
	Misplaced                   bool
	Best                        string
}

type compView struct {
	ID, Unit, UnitName, Name, Kind, Why string
	Recommended                         string
	Row, Height                         int
	Count                               int
	CountLabel                          string
	HasFill                             bool
	Fill                                int // percent, may exceed 100
	FillBar                             int // clamped for drawing
	Slots                               []slotView
	More                                int
	Items                               []itemView
}

type rowView struct {
	Height int
	Gap    bool // empty space (cm) that keeps door and body to the same scale
	Comps  []compView
}

type unitTab struct {
	ID, Name string
	Current  bool
}

type fridgeView struct {
	Unit       string
	Units      []unitTab // drawn as tabs when there is more than one
	Body, Door []rowView
}

type stock struct {
	units   []*core.Record // every unit, by sort
	unit    *core.Record   // the one shown
	all     []*core.Record // every compartment, in layoutOrder
	byComp  map[string][]*core.Record
	now     time.Time
	typeFor map[string][]string // type id -> compartments recommended for it, in layoutOrder
	cold    map[string]bool     // compartment id -> in a cold unit
}

// layoutOrder lists the units by sort and every compartment by its unit's
// sort, then row and sort: what "the first recommended compartment" means.
func layoutOrder(app core.App) (units, comps []*core.Record, err error) {
	if units, err = app.FindRecordsByFilter("units", "", "sort", 0, 0); err != nil {
		return nil, nil, err
	}
	if comps, err = app.FindRecordsByFilter("compartments", "", "row,sort", 0, 0); err != nil {
		return nil, nil, err
	}
	pos := make(map[string]int, len(units))
	for i, u := range units {
		pos[u.Id] = i
	}
	slices.SortStableFunc(comps, func(a, b *core.Record) int {
		return cmp.Compare(pos[a.GetString("unit")], pos[b.GetString("unit")])
	})
	return units, comps, nil
}

// coldComps tells which compartments are in the cold: fridges and freezers
// are, pantries are not.
func coldComps(units, comps []*core.Record) map[string]bool {
	cold := map[string]bool{}
	for _, u := range units {
		k := u.GetString("kind")
		cold[u.Id] = k == "fridge" || k == "freezer"
	}
	out := make(map[string]bool, len(comps))
	for _, c := range comps {
		out[c.Id] = cold[c.GetString("unit")]
	}
	return out
}

// coldOf is whether a product needs the cold (always, opened, never): its
// own setting, else its type's, else always.
func coldOf(p, typ *core.Record) string {
	return orDefault(orDefault(p.GetString("cold"), typ.GetString("cold")), "always")
}

// needsCold says whether something must go in the cold now.
func needsCold(cold string, opened bool) bool {
	return cold == "always" || cold == "" || (cold == "opened" && opened)
}

// loadStock reads every unit and compartment with everything stored, and
// picks the unit to show: unitID, or the first one when empty.
// ponytail: loads the whole house on every page; fine for one household.
func loadStock(app core.App, now time.Time, unitID string) (*stock, error) {
	units, all, err := layoutOrder(app)
	if err != nil {
		return nil, err
	}
	s := &stock{units: units, all: all, byComp: map[string][]*core.Record{}, now: now, typeFor: map[string][]string{}, cold: coldComps(units, all)}
	for _, u := range units {
		if unitID == "" || u.Id == unitID {
			s.unit = u
			break
		}
	}
	if s.unit == nil {
		return nil, errNotFound
	}
	if errs := app.ExpandRecords(all, []string{"types"}, nil); len(errs) > 0 {
		return nil, firstErr(errs)
	}
	for _, c := range all {
		for _, t := range c.GetStringSlice("types") {
			s.typeFor[t] = append(s.typeFor[t], c.Id)
		}
	}

	items, err := app.FindRecordsByFilter("items", "removedAt = ''", "-created", 0, 0)
	if err != nil {
		return nil, err
	}
	if errs := app.ExpandRecords(items, []string{"product.type"}, nil); len(errs) > 0 {
		return nil, firstErr(errs)
	}
	for _, it := range items {
		c := it.GetString("compartment")
		s.byComp[c] = append(s.byComp[c], it)
	}
	return s, nil
}

func firstErr(errs map[string]error) error {
	for _, e := range errs {
		return e
	}
	return nil
}

// compsOf lists a unit's compartments in layout order.
func (s *stock) compsOf(unitID string) (comps []*core.Record) {
	for _, c := range s.all {
		if c.GetString("unit") == unitID {
			comps = append(comps, c)
		}
	}
	return comps
}

func (s *stock) unitName(c *core.Record) string {
	for _, u := range s.units {
		if u.Id == c.GetString("unit") {
			return u.GetString("name")
		}
	}
	return ""
}

// label names a compartment, with its unit when there is more than one.
func (s *stock) label(c *core.Record) string {
	if len(s.units) > 1 {
		return s.unitName(c) + " · " + c.GetString("name")
	}
	return c.GetString("name")
}

func (s *stock) compName(id string) string {
	for _, c := range s.all {
		if c.Id == id {
			return s.label(c)
		}
	}
	return ""
}

func (s *stock) itemView(it *core.Record, compID string) itemView {
	p := it.ExpandedOne("product")
	typ := p.ExpandedOne("type")
	maxOpen := p.GetInt("maxDaysOpen")
	if maxOpen == 0 {
		maxOpen = typ.GetInt("maxDaysOpen")
	}
	st := itemStatus(s.now, it.GetDateTime("expiresOn").Time(), it.GetDateTime("openedAt").Time(), maxOpen)

	shape, skin, _ := drawnAs(p, typ)
	v := itemView{
		Name: p.GetString("name"), Brand: p.GetString("brand"), Type: typ.GetString("label"),
		Quantity: it.GetString("quantity"),
		Shape:    shape, Skin: skin,
		Chip: st.Chip, ExpLong: st.ExpLong, OpenLabel: st.OpenLabel,
		LevelClass: "ok", LevelText: "",
		HasPct: it.GetInt("remainingPct") > 0, Pct: it.GetInt("remainingPct"),
	}
	switch st.Level {
	case Urgent:
		v.LevelClass, v.LevelText = "u0", ui.Urgent
	case Soon:
		v.LevelClass, v.LevelText = "u1", ui.Soon
	case Watch:
		v.LevelClass, v.LevelText = "u2", ui.Watch
	}
	// A hint, never a constraint: only when none of the type's recommended
	// places holds it. Better in the one for its state (in the cold or not).
	if recs := s.typeFor[typ.Id]; len(recs) > 0 && !slices.Contains(recs, compID) {
		need := needsCold(coldOf(p, typ), !it.GetDateTime("openedAt").IsZero())
		best := recs[0]
		if i := slices.IndexFunc(recs, func(id string) bool { return s.cold[id] == need }); i >= 0 {
			best = recs[i]
		}
		v.Misplaced, v.Best = true, s.compName(best)
	}
	return v
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// drawnAs is how a product is drawn and weighed: its own look (a shape with
// its skin) and size when it has them, else its type's, else plain defaults.
func drawnAs(p, typ *core.Record) (shape, skin, size string) {
	shape, skin = p.GetString("shape"), p.GetString("skin")
	if shape == "" {
		shape, skin = typ.GetString("shape"), typ.GetString("skin")
	}
	return orDefault(shape, "jar"), skin, orDefault(orDefault(p.GetString("size"), typ.GetString("size")), "m")
}

func (s *stock) compView(c *core.Record, withItems bool) compView {
	items := s.byComp[c.Id]
	points := 0
	for _, it := range items {
		p := it.ExpandedOne("product")
		_, _, size := drawnAs(p, p.ExpandedOne("type"))
		points += sizeWeight[size]
	}
	var rec []string
	for _, t := range c.ExpandedAll("types") {
		rec = append(rec, t.GetString("label"))
	}
	v := compView{
		ID: c.Id, Unit: c.GetString("unit"), UnitName: s.unitName(c), Name: c.GetString("name"), Kind: c.GetString("kind"), Why: c.GetString("why"),
		Recommended: strings.Join(rec, ", "),
		Row:         c.GetInt("row"), Height: orHeight(c.GetInt("height")),
		Count: len(items), CountLabel: countLabel(len(items)),
	}
	if capacity := c.GetInt("capacity"); capacity > 0 {
		v.HasFill, v.Fill = true, fillPercent(points, capacity)
		v.FillBar = min(v.Fill, 100)
	}
	for i, it := range items {
		if withItems {
			v.Items = append(v.Items, s.itemView(it, c.Id))
			continue
		}
		if i == cutawayMax {
			v.More = len(items) - cutawayMax
			break
		}
		p := it.ExpandedOne("product")
		shape, skin, _ := drawnAs(p, p.ExpandedOne("type"))
		v.Slots = append(v.Slots, slotView{Shape: shape, Skin: skin, Back: i%3 == 1})
	}
	return v
}

func orHeight(h int) int {
	if h <= 0 {
		return defaultHeight
	}
	return h
}

// groupRows joins consecutive compartments sharing a row number (already
// sorted by row, sort) into one row; a compartment alone in its row is full width.
func groupRows(comps []compView) []rowView {
	var rows []rowView
	for i, c := range comps {
		if i == 0 || c.Row != comps[i-1].Row {
			rows = append(rows, rowView{})
		}
		r := &rows[len(rows)-1]
		r.Comps = append(r.Comps, c)
		r.Height = max(r.Height, c.Height)
	}
	return rows
}

func totalHeight(rows []rowView) (t int) {
	for _, r := range rows {
		t += r.Height
	}
	return
}

// withGap puts the spare height of a shorter column before its last row, so
// small door shelves hang from the top and the bottle shelf stands at the
// bottom, both drawn to the same scale as the body.
func withGap(rows []rowView, bodyTotal int) []rowView {
	gap := bodyTotal - totalHeight(rows)
	if len(rows) < 2 || gap <= 0 {
		return rows
	}
	last := len(rows) - 1
	return append(rows[:last:last], rowView{Gap: true, Height: gap}, rows[last])
}

// layout splits a unit's compartments into the body and door columns, in rows.
func (s *stock) layout(comps []*core.Record) (body, door []rowView) {
	var b, d []compView
	for _, c := range comps {
		if c.GetString("kind") == "door" {
			d = append(d, s.compView(c, false))
		} else {
			b = append(b, s.compView(c, false))
		}
	}
	body = groupRows(b)
	return body, withGap(groupRows(d), totalHeight(body))
}

// fridgePage is the home cutaway of one unit; unitID "" is the first unit.
func fridgePage(app core.App, now time.Time, unitID string) (*fridgeView, error) {
	s, err := loadStock(app, now, unitID)
	if err != nil {
		return nil, err
	}
	v := &fridgeView{Unit: s.unit.GetString("name")}
	v.Body, v.Door = s.layout(s.compsOf(s.unit.Id))
	for _, u := range s.units {
		v.Units = append(v.Units, unitTab{u.Id, u.GetString("name"), u.Id == s.unit.Id})
	}
	return v, nil
}

// compartmentPage is one compartment of any unit, with every item in it.
func compartmentPage(app core.App, id string, now time.Time) (*compView, error) {
	s, err := loadStock(app, now, "")
	if err != nil {
		return nil, err
	}
	for _, c := range s.all {
		if c.Id == id {
			v := s.compView(c, true)
			return &v, nil
		}
	}
	return nil, errNotFound
}
