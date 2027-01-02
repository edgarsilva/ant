package querying

import (
	"database/sql"
	"database/sql/driver"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/internal/testdb"
	"github.com/skudra-go/ant/tests/conformance/fixture"
)

func TestConformanceValuesSource(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		app := fixture.OpenAndSeed(t, target)
		ctx := t.Context()

		wanted := ant.Values(
			app,
			fixture.Wanted{Name: "alice", Rank: 1},
			fixture.Wanted{Name: "carol", Rank: 2},
		)

		listed, err := wanted.OrderBy(&fixture.Wanteds.Rank).All(ctx)
		require.NoError(t, err)
		require.Equal(t, "carol", listed[1].Name)

		found, err := ant.JoinSub(app.Users.OrderBy(&fixture.Users.Name), wanted, ant.EqCol(&fixture.Users.Name, &fixture.Wanteds.Name)).
			Select(func(u *fixture.User, w *fixture.Wanted) string { return u.Name }).
			All(ctx)
		require.NoError(t, err)
		require.Equal(t, []string{"alice", "carol"}, found)
	})
}

// Money is a type of its own over a decimal.
type Money struct{ decimal.Decimal }

// Limit holds a decimal in each form a row of Values can.
type Limit struct {
	ID     int64
	Plain  decimal.Decimal
	Null   decimal.NullDecimal
	Std    sql.Null[decimal.Decimal]
	Point  *decimal.Decimal
	Sized  decimal.Decimal
	Named  decimal.Decimal
	Real   decimal.Decimal
	Embeds Money
}

func (Limit) Configure(b *ant.ModelBuilder[Limit]) {
	b.Column(&Limits.Sized).Precision(5, 2)
	b.Column(&Limits.Named).Type("numeric(5,2)")
	b.Column(&Limits.Real).Type("real")
	b.Column(&Limits.Embeds).Type("numeric(5,2)")
}

var Limits = ant.Fields[Limit]()

// A decimal in Values orders and compares as a number on every database. The
// drivers bind it as text, and with no cast 9 came after 100.
func TestConformanceValuesDecimals(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db := fixture.OpenTickets(t, target)

		row := func(id int64, text string) Limit {
			d := decimal.RequireFromString(text)

			return Limit{
				ID:     id,
				Plain:  d,
				Null:   decimal.NewNullDecimal(d),
				Std:    sql.Null[decimal.Decimal]{V: d, Valid: true},
				Point:  &d,
				Sized:  d,
				Named:  d,
				Real:   d,
				Embeds: Money{d},
			}
		}

		limits := ant.Values(db, row(1, "100"), row(2, "9"), row(3, "10.5"))
		nine := row(0, "9")

		for name, c := range map[string]struct {
			above  ant.Cond
			column ant.Sort
		}{
			"plain":    {ant.Gt(&Limits.Plain, nine.Plain), ant.Col(&Limits.Plain).Asc()},
			"null":     {ant.Gt(&Limits.Null, nine.Null), ant.Col(&Limits.Null).Asc()},
			"std null": {ant.Gt(&Limits.Std, nine.Std), ant.Col(&Limits.Std).Asc()},
			"pointer":  {ant.Gt(&Limits.Point, nine.Point), ant.Col(&Limits.Point).Asc()},
			"sized":    {ant.Gt(&Limits.Sized, nine.Sized), ant.Col(&Limits.Sized).Asc()},
			"named":    {ant.Gt(&Limits.Named, nine.Named), ant.Col(&Limits.Named).Asc()},
			"real":     {ant.Gt(&Limits.Real, nine.Real), ant.Col(&Limits.Real).Asc()},
			"embedded": {ant.Gt(&Limits.Embeds, nine.Embeds), ant.Col(&Limits.Embeds).Asc()},
		} {
			t.Run(name, func(t *testing.T) {
				ordered, err := ant.Pluck(ctx, limits.Order(c.column), &Limits.ID)
				require.NoError(t, err)
				require.Equal(t, []int64{2, 3, 1}, ordered)

				above, err := ant.Pluck(ctx, limits.Where(c.above).OrderBy(&Limits.ID), &Limits.ID)
				require.NoError(t, err)
				require.Equal(t, []int64{1, 3}, above)
			})
		}

		highest, err := ant.MaxOf(ctx, limits, &Limits.Plain)
		require.NoError(t, err)
		require.Equal(t, "100", highest.String())

		// A value compared with the column can have more digits than any row.
		for text, want := range map[string][]int64{"1000": {1, 2, 3}, "10.4999": {2}} {
			below := ant.Lt(&Limits.Plain, decimal.RequireFromString(text))
			found, err := ant.Pluck(ctx, limits.Where(below).OrderBy(&Limits.ID), &Limits.ID)
			require.NoError(t, err)
			require.Equal(t, want, found, text)
		}

		// A NULL stays one, and what is read back is what was given.
		all, err := ant.Values(db, row(1, "10.5"), Limit{ID: 2}).OrderBy(&Limits.ID).All(ctx)
		require.NoError(t, err)
		require.Equal(t, "10.5", all[0].Plain.String())
		require.Equal(t, "10.5", all[0].Point.String())
		require.Nil(t, all[1].Point)
		require.False(t, all[1].Null.Valid)
	})
}

// Cents is a decimal that stores a whole number of cents.
type Cents struct{ decimal.Decimal }

func (c Cents) Value() (driver.Value, error) { return c.Shift(2).IntPart(), nil }

// Declared holds a decimal in columns declared with types PostgreSQL has not.
type Declared struct {
	ID     int64
	Double decimal.Decimal
	Fixed  decimal.Decimal
	Cash   decimal.Decimal
	Cents  Cents
	Text   Money
}

func (Declared) Configure(b *ant.ModelBuilder[Declared]) {
	b.Column(&Declareds.Double).Type("double")
	b.Column(&Declareds.Fixed).Type("fixed(10,2)")
	b.Column(&Declareds.Cash).Type("money")
	b.Column(&Declareds.Text).Type("varchar(80)")
}

var Declareds = ant.Fields[Declared]()

// Whatever number type a decimal's column is declared with, it orders as a
// number. One declared as text, and one that stores a number, are left alone.
func TestConformanceValuesDecimalsOfADeclaredType(t *testing.T) {
	names := []string{"mysql", "mariadb", "sqlite", "sqlserver"}

	testdb.ForOnly(t, names, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db := fixture.OpenTickets(t, target)

		row := func(id int64, text string) Declared {
			d := decimal.RequireFromString(text)

			return Declared{
				ID:     id,
				Double: d,
				Fixed:  d,
				Cash:   d,
				Cents:  Cents{d},
			}
		}

		rows := ant.Values(db, row(1, "100"), row(2, "9"), row(3, "10.5"))

		for name, column := range map[string]ant.Sort{
			"double": ant.Col(&Declareds.Double).Asc(),
			"fixed":  ant.Col(&Declareds.Fixed).Asc(),
			"money":  ant.Col(&Declareds.Cash).Asc(),
			"cents":  ant.Col(&Declareds.Cents).Asc(),
		} {
			ordered, err := ant.Pluck(ctx, rows.Order(column), &Declareds.ID)
			require.NoError(t, err, name)
			require.Equal(t, []int64{2, 3, 1}, ordered, name)
		}

		// More digits than any of these databases has in a decimal.
		long := strings.Repeat("9", 40) + "." + strings.Repeat("7", 35)

		all, err := ant.Values(db, Declared{ID: 1, Text: Money{decimal.RequireFromString(long)}}).
			All(ctx)
		require.NoError(t, err)
		require.Equal(t, long, all[0].Text.String())
	})
}

// Wide holds decimals of many digits.
type Wide struct {
	ID     int64
	Plain  decimal.Decimal
	Embeds Money
}

// WideRow is a row of a table for whole numbers of 38 digits, as many as all
// databases but SQLite have.
type WideRow struct {
	ID     int64
	Amount decimal.Decimal
}

func (WideRow) Configure(b *ant.ModelBuilder[WideRow]) {
	b.Key(&WideRows.ID).NotGenerated()
	b.Column(&WideRows.Amount).Precision(38, 0)
}

// WideDB holds the rows InsertFrom writes.
type WideDB struct {
	ant.Context
	Rows ant.Table[WideRow]
}

var (
	Wides    = ant.Fields[Wide]()
	WideRows = ant.Fields[WideRow]()
)

// A decimal in Values keeps every digit, or is refused where the database has no
// decimal that holds them. A cast of one size for all rows cut a long one to
// 99999 on MySQL, and rounded it on SQL Server.
func TestConformanceValuesWideDecimals(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		target.Connect(t)

		db, err := ant.Open[WideDB](ctx, target.Dialect, target.DSN)
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		require.NoError(t, db.EnsureCreated(ctx))

		plain := func(id int64, text string) Wide {
			return Wide{ID: id, Plain: decimal.RequireFromString(text)}
		}

		embeds := func(id int64, text string) Wide {
			return Wide{ID: id, Embeds: Money{decimal.RequireFromString(text)}}
		}

		whole := strings.Repeat("1234567890", 3) + "12345678"

		for _, text := range []string{
			whole,
			"-" + whole,
			"123456789012345.6789",
			"0.1234567890123456789012345",
			"12345678901234567890123.456789012345678",
		} {
			for _, row := range []Wide{plain(1, text), embeds(1, text)} {
				all, err := ant.Values(db, row, Wide{ID: 2}).OrderBy(&Wides.ID).All(ctx)

				if target.Name == "sqlite" {
					require.Equal(t, ant.KindInvalid, ant.KindOf(err), "%s: %v", text, err)

					continue
				}

				require.NoError(t, err, text)
				require.Equal(t, row.Plain.String(), all[0].Plain.String())
				require.Equal(t, row.Embeds.String(), all[0].Embeds.String())
			}
		}

		// Each row fits a decimal here, and both together do not.
		mixed := ant.Values(
			db,
			embeds(1, whole),
			embeds(2, "0."+strings.Repeat("7", 30)),
		)

		if target.Name == "postgres" {
			all, err := mixed.OrderBy(&Wides.ID).All(ctx)
			require.NoError(t, err)
			require.Equal(t, whole, all[0].Embeds.String())
		} else {
			_, err := mixed.All(ctx)

			var invalid *ant.ValidationError

			require.ErrorAs(t, err, &invalid)
			require.Equal(t, "Embeds", invalid.Field)
			require.Equal(t, ant.KindInvalid, ant.KindOf(err))
		}

		// SQLite keeps a whole number of 18 digits exactly, and no longer fraction.
		if target.Name == "sqlite" {
			whole = whole[:18]
		}

		amount := decimal.RequireFromString(whole)
		source := ant.Values(db, plain(1, whole))

		found, err := source.Where(ant.Eq(&Wides.Plain, amount)).Count(ctx)
		require.NoError(t, err)
		require.EqualValues(t, 1, found)

		n, err := db.Rows.InsertFrom(ctx, ant.Project[WideRow](
			source,
			ant.Into(&WideRows.ID, &Wides.ID),
			ant.Into(&WideRows.Amount, &Wides.Plain),
		))
		require.NoError(t, err)
		require.EqualValues(t, 1, n)

		kept, err := db.Rows.Find(ctx, 1)
		require.NoError(t, err)
		require.Equal(t, whole, kept.Amount.String())
	})
}
