package developer_tooling

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/dialect"
	"github.com/skudra-go/ant/internal/testdb"
	"github.com/skudra-go/ant/tests/conformance/fixture"
)

func TestConformanceMissingFeatures(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		app := fixture.OpenAndSeed(t, target)
		ctx := t.Context()
		_, err := app.Users.FullJoinOn[fixture.Post](
			ant.EqCol(&fixture.Users.ID, &fixture.Posts.UserID),
		).
			Select(func(u *fixture.User, p *fixture.Post) string { return u.Name }).
			All(ctx)

		if fixture.Has(target, dialect.FullJoin) {
			require.NoError(t, err)

			return
		}

		require.ErrorIs(t, err, ant.ErrUnsupported)
		require.Contains(t, err.Error(), target.Dialect.Name(), "the error names the database")
	})
}

func TestConformanceErrors(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		app := fixture.OpenAndSeed(t, target)
		ctx := t.Context()

		err := app.Users.Insert(ctx, &fixture.User{Name: "copy", Email: "alice@example.com"})
		require.Error(t, err)
		require.True(t, ant.IsUniqueViolation(err), "%v", err)

		err = app.Posts.Insert(ctx, &fixture.Post{UserID: 999999, Title: "orphan"})
		require.Error(t, err)
		require.True(t, ant.IsForeignKeyViolation(err), "%v", err)
	})
}

// Shelf can't be deleted while it has a Binder.
type Shelf struct {
	ID      int64
	Binders []Binder
}

func (Shelf) Configure(b *ant.ModelBuilder[Shelf]) {
	b.HasMany(&Shelves.Binders).ForeignKey(&Binders.ShelfID).OnDelete(ant.Restrict)
}

// Binder stands on a Shelf.
type Binder struct {
	ID      int64
	ShelfID int64
}

var (
	Shelves = ant.Fields[Shelf]()
	Binders = ant.Fields[Binder]()
)

type ShelfDB struct {
	ant.Context
	Shelves ant.Table[Shelf]
	Binders ant.Table[Binder]
}

// A delete that ON DELETE RESTRICT refuses is a foreign key violation, as the
// insert of a child with no parent is (#916).
func TestConformanceRestrictedDelete(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()

		db, err := ant.Open[ShelfDB](ctx, target.Dialect, target.DSN)
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		require.NoError(t, db.EnsureCreated(ctx))

		shelf := &Shelf{}
		require.NoError(t, db.Shelves.Insert(ctx, shelf))
		require.NoError(t, db.Binders.Insert(ctx, &Binder{ShelfID: shelf.ID}))

		err = db.Shelves.DeleteByID(ctx, shelf.ID)
		require.Error(t, err)
		require.True(t, ant.IsForeignKeyViolation(err), "%v", err)
		require.Equal(t, ant.KindConflict, ant.KindOf(err), "%v", err)
		require.Equal(t, "23503", ant.SQLState(err), "%v", err)
	})
}
