package sqlserver

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant/schema"
)

// A unique key takes one row with no value on SQL Server, so a plan that makes
// one on a nullable column says so, and how to allow more (#847).
func TestNullWarning(t *testing.T) {
	d := Dialect.(schema.Provider).Migrations()

	table := func(change func(*schema.Table)) *schema.Schema {
		users := &schema.Table{
			Name: "users",
			Columns: []*schema.Column{
				{Name: "id", Type: "bigint"},
				{Name: "name", Type: "nvarchar(100)"},
				{Name: "phone", Type: "nvarchar(100)", Nullable: true},
				{Name: "fax", Type: "nvarchar(100)", Nullable: true},
			},
		}

		if change != nil {
			change(users)
		}

		return &schema.Schema{Format: schema.Format, Tables: []*schema.Table{users}}
	}

	constraint := func(columns ...string) *schema.Schema {
		return table(func(t *schema.Table) {
			t.Uniques = []*schema.Key{{Name: "users_key", Columns: columns}}
		})
	}

	index := func(unique bool, where string) *schema.Schema {
		return table(func(t *schema.Table) {
			t.Indexes = []*schema.Index{{
				Name:   "users_idx",
				Parts:  []schema.IndexPart{{Column: "phone"}},
				Unique: unique,
				Where:  where,
			}}
		})
	}

	const (
		phone = `with no phone can break it. To allow them, use b.Index(...).Unique().Where("[phone] IS NOT NULL") in the model`
		tag   = ", in place of the `unique` tag."
	)

	for name, c := range map[string]struct {
		to   *schema.Schema
		want string
	}{
		"a constraint": {constraint("phone"), phone + tag},
		"a constraint on two columns": {
			constraint("name", "phone", "fax"),
			`with no phone or fax can break it. To allow them, use b.Index(...).Unique().Where("[phone] IS NOT NULL AND [fax] IS NOT NULL") in the model` + tag,
		},
		"a constraint on a required column": {constraint("name"), ""},
		"an index":                          {index(true, ""), phone + "."},
		"an index that is not unique":       {index(false, ""), ""},
		"an index without the NULLs":        {index(true, "phone IS NOT NULL"), ""},
		"an index without them, quoted":     {index(true, "name <> '' AND [phone] is not null"), ""},
		"an index with another filter": {
			index(true, "cellphone IS NOT NULL"),
			`Where("cellphone IS NOT NULL AND [phone] IS NOT NULL")`,
		},
	} {
		for from, s := range map[string]*schema.Schema{
			"a table that is there": table(nil),
			"a new table":           {Format: schema.Format},
		} {
			t.Run(name+" on "+from, func(t *testing.T) {
				plan, err := schema.Diff(s, c.to)
				require.NoError(t, err)

				var warnings []string

				for _, change := range plan.Changes {
					warnings = append(warnings, d.Warning(change))
				}

				got := strings.Join(warnings, "\n")

				if c.want == "" {
					require.NotContains(t, got, "NULL as a value")

					return
				}

				require.Contains(t, got, c.want)
			})
		}
	}
}

// A column named by a word of SQL Server's own is quoted in the filter, which
// fails without that (error 156).
func TestNullWarningQuotesTheColumn(t *testing.T) {
	require.Contains(
		t,
		migrations(t).Warning(schema.AddUnique{
			Table:    schema.Ref{Name: "lines"},
			Key:      &schema.Key{Name: "lines_order_key", Columns: []string{"order"}},
			Nullable: []string{"order"},
		}),
		`Where("[order] IS NOT NULL")`,
	)
}

// A required column that becomes optional leaves its unique key as it was, and
// SQL Server makes the key again around the change. From then on the key takes
// one row with no value, so the script says so, for that column alone.
func TestNullWarningOnAColumnThatBecomesOptional(t *testing.T) {
	d := migrations(t)

	before := func(change func(*schema.Table)) *schema.Schema {
		users := &schema.Table{
			Name: "users",
			Columns: []*schema.Column{
				{Name: "name", Type: "nvarchar(100)"},
				{Name: "phone", Type: "nvarchar(100)"},
				{Name: "fax", Type: "nvarchar(100)", Nullable: true},
			},
		}

		change(users)

		return &schema.Schema{Format: schema.Format, Tables: []*schema.Table{users}}
	}

	constraint := func(columns ...string) *schema.Schema {
		return before(func(t *schema.Table) {
			t.Uniques = []*schema.Key{{Name: "users_key", Columns: columns}}
		})
	}

	index := func(unique bool, where string) *schema.Schema {
		return before(func(t *schema.Table) {
			t.Indexes = []*schema.Index{{
				Name:   "users_idx",
				Parts:  []schema.IndexPart{{Column: "phone"}},
				Unique: unique,
				Where:  where,
			}}
		})
	}

	optional := func(t *schema.Table) { t.Column("phone").Nullable = true }

	for name, c := range map[string]struct {
		from   *schema.Schema
		change func(*schema.Table)
		want   string
		rename []string
	}{
		"a constraint": {constraint("phone"), optional, `Where("[phone] IS NOT NULL")`, nil},
		"a constraint with a column that was optional": {
			constraint("phone", "fax"), optional, `Where("[phone] IS NOT NULL")`, nil,
		},
		"a constraint on another column": {constraint("name"), optional, "", nil},
		"an index":                       {index(true, ""), optional, `Where("[phone] IS NOT NULL")`, nil},
		"an index that is not unique":    {index(false, ""), optional, "", nil},
		"an index without the NULLs":     {index(true, "phone IS NOT NULL"), optional, "", nil},
		"a renamed column": {
			constraint("phone"),
			func(t *schema.Table) {
				optional(t)
				t.Column("phone").Name = "mobile"
				t.Uniques[0].Columns = []string{"mobile"}
			},
			`Where("[mobile] IS NOT NULL")`,
			[]string{"users.phone=mobile"},
		},
		"a column that was optional and changes its type": {
			constraint("fax"),
			func(t *schema.Table) { t.Column("fax").Type = "nvarchar(200)" },
			"",
			nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			to := c.from.Clone()
			c.change(to.Tables[0])

			plan, err := schema.Diff(c.from, to, c.rename...)
			require.NoError(t, err)

			script, err := schema.Script(d, plan)
			require.NoError(t, err)

			if c.want == "" {
				require.NotContains(t, script, "NULL as a value")

				return
			}

			require.Equal(t, 1, strings.Count(script, "NULL as a value"), script)
			require.Contains(t, script, c.want)
		})
	}
}
