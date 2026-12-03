package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// Whether things need the cold: always (minced meat), once opened (a UHT
// brick waits closed in the pantry) or never. Fridges and freezers are cold,
// pantries are not. A product may override its type's; empty = the type's.
// What spoils is "always" and sauces, preserves and drinks "opened", so no
// suggestion moves until a place out of the cold is set.
func init() {
	values := []string{"always", "opened", "never"}
	opened := map[string]bool{"sauce": true, "preserve": true, "drink": true}
	m.Register(func(app core.App) error {
		types, err := app.FindCollectionByNameOrId("types")
		if err != nil {
			return err
		}
		types.Fields.Add(&core.SelectField{Name: "cold", MaxSelect: 1, Values: values, Help: "Needs the cold: always, once opened, never. Empty = always"})
		if err := app.Save(types); err != nil {
			return err
		}
		products, err := app.FindCollectionByNameOrId("products")
		if err != nil {
			return err
		}
		products.Fields.Add(&core.SelectField{Name: "cold", MaxSelect: 1, Values: values, Help: "Overrides the type's. Empty = the type's"})
		if err := app.Save(products); err != nil {
			return err
		}
		recs, err := app.FindAllRecords(types)
		if err != nil {
			return err
		}
		for _, r := range recs {
			r.Set("cold", "always")
			if opened[r.GetString("key")] {
				r.Set("cold", "opened")
			}
			if err := app.Save(r); err != nil {
				return err
			}
		}
		return nil
	}, func(app core.App) error {
		for _, name := range []string{"types", "products"} {
			c, err := app.FindCollectionByNameOrId(name)
			if err != nil {
				return err
			}
			c.Fields.RemoveByName("cold")
			if err := app.Save(c); err != nil {
				return err
			}
		}
		return nil
	})
}
