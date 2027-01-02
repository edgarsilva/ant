package writing

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/dialect"
	"github.com/skudra-go/ant/internal/testdb"
	"github.com/skudra-go/ant/tests/conformance/fixture"
)

// Ballot is what a Tally is computed from.
type Ballot struct {
	ID     int64
	Votes  *int
	Amount decimal.Decimal
}

func (Ballot) Configure(b *ant.ModelBuilder[Ballot]) { b.Key(&Ballots.ID).NotGenerated() }

var Ballots = ant.Fields[Ballot]()

// Tally has an integer column that holds NULL, and one that does not.
type Tally struct {
	ID    int64
	Name  string
	Votes *int
	Total int64
}

func (Tally) Configure(b *ant.ModelBuilder[Tally]) { b.Index(&Tallies.Name).Unique() }

var Tallies = ant.Fields[Tally]()

type TallyDB struct {
	ant.Context
	Ballots ant.Table[Ballot]
	Tallies ant.Table[Tally]
}

// InsertFrom stores an integer computed with a decimal as an integer, as SetExpr
// does. SQLite kept the fraction, and the next read of the row failed (#899).
func TestConformanceInsertFromAnIntegerFromADecimal(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		number := func(n int) *int { return &n }

		db, err := ant.Open[TallyDB](ctx, target.Dialect, target.DSN)
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })

		require.NoError(t, db.EnsureCreated(ctx))

		large := 1<<53 + 1
		one, four := decimal.NewFromInt(1), decimal.NewFromInt(4)

		for i, ballot := range []Ballot{
			{Votes: number(10), Amount: four},
			{Votes: number(-10), Amount: four},
			{Amount: decimal.RequireFromString("3.50")},
			{Votes: &large, Amount: one},
		} {
			ballot.ID = int64(i + 1)
			require.NoError(t, db.Ballots.Insert(ctx, &ballot))
		}

		votes, amount := ant.Col(&Ballots.Votes), ant.Col(&Ballots.Amount)
		small := db.Ballots.Where(ant.Lte(&Ballots.ID, 3))

		for _, tc := range []struct {
			name string
			from *ant.Query[Ballot]
			// votes and total are the values the row is made of.
			votes ant.Expr[*int]
			total ant.Expr[int64]
			// SQL Server cuts a fraction off, and the others round it.
			rounded, cut Tally
		}{
			{
				"a column",
				db.Ballots.Where(ant.Eq(&Ballots.ID, 2)),
				votes.DivExpr(amount),
				ant.Col(&Ballots.ID).TimesExpr(amount),
				Tally{Votes: number(-3), Total: 8},
				Tally{Votes: number(-2), Total: 8},
			},
			{
				"NULL",
				db.Ballots.Where(ant.Eq(&Ballots.ID, 3)),
				votes.DivExpr(amount),
				ant.Col(&Ballots.ID).TimesExpr(amount),
				Tally{Total: 11},
				Tally{Total: 10},
			},
			{
				"a large count",
				db.Ballots.Where(ant.Eq(&Ballots.ID, 4)),
				votes.TimesExpr(amount),
				ant.Col(&Ballots.ID),
				Tally{Votes: &large, Total: 4},
				Tally{Votes: &large, Total: 4},
			},
			{
				"aggregates",
				small,
				ant.MaxExpr(votes).DivExpr(ant.MaxExpr(amount)),
				ant.Count().TimesExpr(ant.MinExpr(amount)),
				Tally{Votes: number(3), Total: 11},
				Tally{Votes: number(2), Total: 10},
			},
			{
				"an aggregate of a quotient",
				small,
				ant.MaxExpr(votes.DivExpr(amount)),
				ant.Count(),
				Tally{Votes: number(3), Total: 3},
				Tally{Votes: number(2), Total: 3},
			},
			{
				"a subquery",
				db.Ballots.Where(ant.Eq(&Ballots.ID, 1)),
				ant.SubExpr(small, ant.MaxExpr(votes).DivExpr(ant.MaxExpr(amount))).Expr(),
				ant.Col(&Ballots.ID),
				Tally{Votes: number(3), Total: 1},
				Tally{Votes: number(2), Total: 1},
			},
		} {
			want := tc.rounded

			if target.Name == "sqlserver" {
				want = tc.cut
			}

			rows := ant.Project[Tally](
				tc.from,
				ant.IntoExpr(&Tallies.Name, ant.SQL[string]("'"+tc.name+"'")),
				ant.IntoExpr(&Tallies.Votes, tc.votes),
				ant.IntoExpr(&Tallies.Total, tc.total),
			)

			n, err := db.Tallies.InsertFrom(ctx, rows)
			require.NoError(t, err, tc.name)
			require.EqualValues(t, 1, n, tc.name)

			tally, err := db.Tallies.Where(ant.Eq(&Tallies.Name, tc.name)).Single(ctx)
			require.NoError(t, err, tc.name)
			require.Equal(t, want.Votes, tally.Votes, tc.name)
			require.Equal(t, want.Total, tally.Total, tc.name)

			if !fixture.Has(target, dialect.OnConflict) {
				continue
			}

			// The row is there, so the same insert updates it.
			_, err = db.Tallies.Where(ant.Eq(&Tallies.Name, tc.name)).
				Update(ctx, ant.Set(&Tallies.Votes, number(7)), ant.Set(&Tallies.Total, 7))
			require.NoError(t, err, tc.name)

			_, err = db.Tallies.InsertFrom(
				ctx,
				rows,
				ant.WithConflict(ant.OnConflict(&Tallies.Name).DoUpdate()),
			)
			require.NoError(t, err, tc.name)

			tally, err = db.Tallies.Where(ant.Eq(&Tallies.Name, tc.name)).Single(ctx)
			require.NoError(t, err, tc.name)
			require.Equal(t, want.Votes, tally.Votes, "%s, updated", tc.name)
			require.Equal(t, want.Total, tally.Total, "%s, updated", tc.name)
		}
	})
}
