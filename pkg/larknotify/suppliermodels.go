package larknotify

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// The supplier archive card: which models a save added, removed or repriced.
// A discount is the share of the list price the supplier charges, so 75 means
// 75% of list price: the lower it is, the more the row costs.

// SupplierModelKind says what happened to one row of a supplier's model list.
type SupplierModelKind string

const (
	SupplierModelAdded    SupplierModelKind = "added"
	SupplierModelRemoved  SupplierModelKind = "removed"
	SupplierModelRepriced SupplierModelKind = "repriced"
)

// SupplierModelChange is one row a save added, removed or repriced. OldDiscount
// is empty for an added row, NewDiscount for a removed one; both are a share of
// the list price paid.
type SupplierModelChange struct {
	Kind        SupplierModelKind
	Model       string
	Variant     string
	OldDiscount *float64
	NewDiscount *float64
}

// SupplierModelsReport is what one save changed in a supplier's model list.
type SupplierModelsReport struct {
	SupplierCode string
	SupplierName string
	Operator     string
	At           time.Time
	Changes      []SupplierModelChange
}

// Message keys of the supplier model card. They are declared again in
// i18n/keys.go and written in i18n/locales/*.yaml.
const (
	MsgSupplierModelsTitle        = "lark.supplier_models_title"
	MsgSupplierModelsFieldAdded   = "lark.supplier_models_field_added"
	MsgSupplierModelsFieldRemoved = "lark.supplier_models_field_removed"
	MsgSupplierModelsFieldPrice   = "lark.supplier_models_field_price"
	MsgSupplierModelsRow          = "lark.supplier_models_row"
	MsgSupplierModelsPriceRow     = "lark.supplier_models_price_row"
	MsgSupplierModelsNoDiscount   = "lark.supplier_models_no_discount"
	MsgSupplierModelsMore         = "lark.supplier_models_more"
	MsgSupplierModelsNote         = "lark.supplier_models_note"
)

// MaxSupplierModelChanges is how many rows one field lists; the rest are
// counted.
const MaxSupplierModelChanges = 20

// supplierModelRowName is the row as the archive shows it: the model name and,
// when the supplier offers more than one variant of it, the variant.
func supplierModelRowName(change SupplierModelChange) string {
	if variant := strings.TrimSpace(change.Variant); variant != "" {
		return change.Model + " · " + variant
	}
	return change.Model
}

// SupplierModelsCard is the message for one save of a supplier's model list:
// the models added, the models removed and the models whose discount changed.
// It is orange when a model was removed, blue otherwise. The caller sends it
// only when there is at least one change.
func SupplierModelsCard(report SupplierModelsReport, tr Translator) Card {
	byKind := map[SupplierModelKind][]SupplierModelChange{}
	for _, change := range report.Changes {
		byKind[change.Kind] = append(byKind[change.Kind], change)
	}
	for kind := range byKind {
		slices.SortStableFunc(byKind[kind], func(a, b SupplierModelChange) int {
			return strings.Compare(supplierModelRowName(a), supplierModelRowName(b))
		})
	}
	discount := func(v *float64) string {
		if v == nil {
			return tr(MsgSupplierModelsNoDiscount, nil)
		}
		return strconv.FormatFloat(*v, 'f', -1, 64) + "%"
	}
	lines := func(changes []SupplierModelChange, text func(SupplierModelChange) string) string {
		shown := changes[:min(len(changes), MaxSupplierModelChanges)]
		out := make([]string, 0, len(shown)+1)
		for _, change := range shown {
			out = append(out, text(change))
		}
		if extra := len(changes) - len(shown); extra > 0 {
			out = append(out, tr(MsgSupplierModelsMore, map[string]any{"Count": extra}))
		}
		return strings.Join(out, "\n")
	}

	color := "blue"
	var fields []Field
	if added := byKind[SupplierModelAdded]; len(added) > 0 {
		fields = append(fields, Field{Name: tr(MsgSupplierModelsFieldAdded, nil), Value: lines(added, func(c SupplierModelChange) string {
			return tr(MsgSupplierModelsRow, map[string]any{"Model": supplierModelRowName(c), "Discount": discount(c.NewDiscount)})
		})})
	}
	if removed := byKind[SupplierModelRemoved]; len(removed) > 0 {
		fields = append(fields, Field{Name: tr(MsgSupplierModelsFieldRemoved, nil), Value: lines(removed, func(c SupplierModelChange) string {
			return tr(MsgSupplierModelsRow, map[string]any{"Model": supplierModelRowName(c), "Discount": discount(c.OldDiscount)})
		})})
		color = "orange"
	}
	if repriced := byKind[SupplierModelRepriced]; len(repriced) > 0 {
		fields = append(fields, Field{Name: tr(MsgSupplierModelsFieldPrice, nil), Value: lines(repriced, func(c SupplierModelChange) string {
			return tr(MsgSupplierModelsPriceRow, map[string]any{"Model": supplierModelRowName(c), "From": discount(c.OldDiscount), "To": discount(c.NewDiscount)})
		})})
	}

	supplier := strings.TrimSpace(report.SupplierCode)
	if name := strings.TrimSpace(report.SupplierName); name != "" {
		if supplier != "" {
			supplier += " "
		}
		supplier += name
	}
	operator := strings.TrimSpace(report.Operator)
	if operator == "" {
		operator = "-"
	}
	return Card{
		Title:  tr(MsgSupplierModelsTitle, map[string]any{"Supplier": supplier}),
		Color:  color,
		Fields: fields,
		Note: tr(MsgSupplierModelsNote, map[string]any{
			"Operator": operator,
			"Time":     report.At.Format("2006-01-02 15:04"),
		}),
	}
}
