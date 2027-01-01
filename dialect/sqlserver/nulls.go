package sqlserver

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/skudra-go/ant/schema"
)

// NullWarning says which unique keys take one row with no value, where the other
// databases take many, and names the filtered index that takes many here too
// (#847).
func (parts) NullWarning(d *schema.Dialect, change schema.Change) string {
	switch c := change.(type) {
	case schema.CreateTable:
		var out []string

		for _, key := range c.Table.Uniques {
			if w := oneNull(d, c.Table.Ref(), c.Table.Nullable(key.Columns), ""); w != "" {
				out = append(out, w+inPlaceOfTag)
			}
		}

		return strings.Join(out, " ")
	case schema.AddUnique:
		if w := oneNull(d, c.Table, c.Nullable, ""); w != "" {
			return w + inPlaceOfTag
		}

		return ""
	case schema.CreateIndex:
		if w := oneNull(d, c.Table, c.Nullable, c.Index.Where); w != "" {
			return w + "."
		}

		return ""
	default:
		return ""
	}
}

// inPlaceOfTag ends the warning for a unique constraint: with the index beside
// the tag that makes it, the constraint still takes one NULL.
const inPlaceOfTag = ", in place of the `unique` tag."

// oneNull is the warning for a unique key of table whose columns in nullable can
// hold NULL, without its full stop, unless where, the key's filter, leaves those
// rows out.
func oneNull(d *schema.Dialect, table schema.Ref, nullable []string, where string) string {
	var (
		columns []string
		filter  []string
	)

	if where != "" {
		filter = append(filter, where)
	}

	for _, column := range nullable {
		if notNull(column).MatchString(where) {
			continue
		}

		columns = append(columns, column)
		filter = append(filter, d.Quote(column)+" IS NOT NULL")
	}

	if len(columns) == 0 {
		return ""
	}

	return fmt.Sprintf(
		"SQL Server takes NULL as a value like any other in a unique key, so two rows of %s with no %s can break it. To allow them, use b.Index(...).Unique().Where(%q) in the model",
		table,
		strings.Join(columns, " or "),
		strings.Join(filter, " AND "),
	)
}

// notNull matches the condition that leaves out the rows without a column. A
// filter of an index on SQL Server has no OR, so the condition holds for all.
func notNull(column string) *regexp.Regexp {
	return regexp.MustCompile(
		`(?i)(?:^|[^\w.])[\["]?` + regexp.QuoteMeta(column) + `[\]"]?\s+IS\s+NOT\s+NULL\b`,
	)
}
