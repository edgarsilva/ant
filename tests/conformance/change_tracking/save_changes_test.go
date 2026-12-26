package change_tracking

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/internal/testdb"
	"github.com/skudra-go/ant/qb"
	"github.com/skudra-go/ant/tests/conformance/fixture"
)

func TestAddChildInMovingSlice(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		app := fixture.OpenApp(t, target)
		user := fixture.SeedUsers(t, app, "Alice", 30)[0]
		post := fixture.Post{UserID: user.ID, Title: "new"}
		user.Posts = []fixture.Post{post}
		require.NoError(t, ant.Add(ctx, app, &user.Posts[0]))
		user.Posts = append(user.Posts, fixture.Post{Title: "other"})

		require.NoError(t, ant.Add(ctx, app, &post))
		require.NoError(t, app.SaveChanges(ctx))

		titles, err := ant.Pluck(
			ctx,
			app.Posts.Where(ant.Eq(&fixture.Posts.UserID, user.ID)),
			&fixture.Posts.Title,
		)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"new", "new", "other"}, titles)

		user.Posts = append(user.Posts, fixture.Post{Title: "last"})
		require.NoError(t, ant.Add(ctx, app, &user.Posts[2]))
		user.Posts = slices.Delete(user.Posts, 0, 1)
		user.Posts = append(user.Posts, fixture.Post{UserID: user.ID, Title: "cancelled"})
		require.NoError(t, ant.Add(ctx, app, &user.Posts[2]))
		user.Posts = user.Posts[:2]

		require.NoError(t, app.SaveChanges(ctx))
		require.NotZero(t, user.Posts[1].ID)

		titles, err = ant.Pluck(
			ctx,
			app.Posts.Where(ant.Eq(&fixture.Posts.UserID, user.ID)),
			&fixture.Posts.Title,
		)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"new", "other", "last"}, titles)
	})
}

func TestAddChildWithPreviousOwner(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		app := fixture.OpenApp(t, target)
		users := fixture.SeedUsers(t, app, "Alice", 30, "Bob", 31)
		user := users[1]
		user.Posts = []fixture.Post{{UserID: users[0].ID, Title: "moved"}}
		require.NoError(t, ant.Add(ctx, app, &user.Posts[0]))
		user.Posts = append(user.Posts, fixture.Post{Title: "other"})

		require.NoError(t, app.SaveChanges(ctx))
		posts, err := app.Posts.NoTracking().Where(ant.Eq(&fixture.Posts.Title, "moved")).All(ctx)
		require.NoError(t, err)
		require.Len(t, posts, 1)
		require.Equal(t, user.ID, posts[0].UserID)
	})
}

func TestRemoveAfterAddInSlice(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		app := fixture.OpenApp(t, target)
		user := fixture.SeedUsers(t, app, "Alice", 30)[0]
		user.Posts = []fixture.Post{{Title: "new"}}
		require.NoError(t, ant.Add(ctx, app, &user.Posts[0]))
		require.NoError(t, ant.Remove(ctx, app, &user.Posts[0]))
		require.NoError(t, app.SaveChanges(ctx))
		require.NotZero(t, user.Posts[0].ID)

		user.Posts = append(user.Posts, fixture.Post{Title: "cancelled"})
		child := &user.Posts[1]
		require.NoError(t, ant.Add(ctx, app, child))

		user.Posts = user.Posts[:1]

		require.NoError(t, ant.Remove(ctx, app, child))
		require.NoError(t, app.SaveChanges(ctx))
		titles, err := ant.Pluck(ctx, app.Posts.AllRows(), &fixture.Posts.Title)
		require.NoError(t, err)
		require.Equal(t, []string{"new"}, titles)
	})
}

func TestAddBeforeTrackingParent(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db := fixture.OpenApp(t, target)
		user := fixture.SeedUsers(t, db, "Alice", 30)[0]
		app := ant.Session(db)
		user.Posts = []fixture.Post{{UserID: user.ID, Title: "first"}}
		require.NoError(t, ant.Add(ctx, app, &user.Posts[0]))
		require.NoError(t, ant.Attach(ctx, app, user))
		user.Posts = append(user.Posts, fixture.Post{Title: "second"})

		require.NoError(t, app.SaveChanges(ctx))
		titles, err := ant.Pluck(ctx, app.Posts.AllRows(), &fixture.Posts.Title)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"first", "second"}, titles)
	})
}

func TestRepeatAddAfterMovingIntoSlice(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		app := fixture.OpenApp(t, target)
		user := fixture.SeedUsers(t, app, "Alice", 30)[0]
		posts := []fixture.Post{{Title: "first", UserID: user.ID}}
		require.NoError(t, ant.Add(ctx, app, &posts[0]))
		user.Posts = posts
		require.NoError(t, ant.Add(ctx, app, &user.Posts[0]))
		user.Posts = append(user.Posts, fixture.Post{Title: "second"})

		require.NoError(t, app.SaveChanges(ctx))
		titles, err := ant.Pluck(ctx, app.Posts.AllRows(), &fixture.Posts.Title)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"first", "second"}, titles)
	})
}

func TestAddParentRollback(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db, err := ant.Open[fixture.NodeDB](ctx, target.Dialect, target.DSN)
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		require.NoError(t, db.EnsureCreated(ctx))
		app := ant.Session(db)
		root := &fixture.Node{Name: "root", Children: []fixture.Node{{Name: "child"}}}
		require.NoError(t, ant.Add(ctx, app, &root.Children[0]))
		tx, err := ant.Begin(ctx, app)
		require.NoError(t, err)
		require.NoError(t, ant.Add(ctx, tx, root))
		require.NoError(t, tx.Rollback())
		require.NoError(t, app.SaveChanges(ctx))
		names, err := ant.Pluck(ctx, db.Nodes.AllRows(), &fixture.Nodes.Name)
		require.NoError(t, err)
		require.Equal(t, []string{"child"}, names)
	})
}

type Shelf struct {
	ID    int64
	Books []Book
}

type Book struct {
	ID      string
	ShelfID int64
}

type Library struct {
	ant.Context
	Shelves ant.Table[Shelf]
	Books   ant.Table[Book]
}

func TestCancelSliceAddWithAssignedKey(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db, err := ant.Open[Library](ctx, target.Dialect, target.DSN)
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		require.NoError(t, db.EnsureCreated(ctx))

		shelf := &Shelf{}
		require.NoError(t, db.Shelves.Insert(ctx, shelf))

		for _, name := range []string{"untracked", "attached", "rollback", "later add"} {
			t.Run(name, func(t *testing.T) {
				app := ant.Session(db)
				owner := &Shelf{ID: shelf.ID, Books: []Book{{ID: name, ShelfID: shelf.ID}}}
				book := &owner.Books[0]
				require.NoError(t, db.Books.Insert(ctx, book))

				require.NoError(t, ant.Attach(ctx, app, owner))

				switch name {
				case "rollback", "later add":
					tx, err := ant.Begin(ctx, app)
					require.NoError(t, err)
					require.NoError(t, ant.Add(ctx, tx, book))

					if name == "later add" {
						require.NoError(t, ant.Add(ctx, app, book))
					}

					require.NoError(t, tx.Rollback())
				default:
					if name == "attached" {
						require.NoError(t, ant.Attach(ctx, app, book))
					}

					require.NoError(t, ant.Add(ctx, app, book))
				}

				owner.Books = nil

				require.NoError(t, ant.Remove(ctx, app, book))
				require.NoError(t, app.SaveChanges(ctx))
				_, err := db.Books.Find(ctx, book.ID)

				if name == "rollback" {
					require.ErrorIs(t, err, ant.ErrNotFound)
				} else {
					require.NoError(t, err)
				}
			})
		}
	})
}

func TestAddOnlyChecksDirectSlicesOfTrackedParents(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db, err := ant.Open[fixture.NodeDB](ctx, target.Dialect, target.DSN)
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })

		app := ant.Session(db)
		root := &fixture.Node{Children: []fixture.Node{{Children: []fixture.Node{{}}}}}
		middle := &root.Children[0]
		leaf := &middle.Children[0]

		require.NoError(t, ant.Add(ctx, app, root))
		require.NoError(t, ant.Add(ctx, app, middle))
		require.NoError(t, ant.Add(ctx, app, leaf))

		tracked, err := ant.Tracked[fixture.Node](ctx, app)
		require.NoError(t, err)
		require.Len(t, tracked, 2)
		require.Same(t, root, tracked[0])
		require.Same(t, leaf, tracked[1])
	})
}

func TestAddInTree(t *testing.T) {
	for _, name := range []string{"child first", "nested root only", "nested tracked parent", "initially empty"} {
		t.Run(name, func(t *testing.T) {
			testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
				ctx := t.Context()
				db, err := ant.Open[fixture.NodeDB](ctx, target.Dialect, target.DSN)
				require.NoError(t, err)
				t.Cleanup(func() { db.Close() })
				require.NoError(t, db.EnsureCreated(ctx))
				app := ant.Session(db)
				root := &fixture.Node{Name: "root"}
				parent := root
				want := []string{"root", "child", "other"}

				switch name {
				case "nested root only", "nested tracked parent":
					require.NoError(t, ant.Add(ctx, app, root))
					root.Children = []fixture.Node{{Name: "middle"}}

					if name == "nested tracked parent" {
						require.NoError(t, app.SaveChanges(ctx))
					}

					parent = &root.Children[0]

					want = append(want, "middle")
				case "initially empty":
					require.NoError(t, ant.Add(ctx, app, root))
					require.NoError(t, ant.Add(ctx, app, &fixture.Node{Name: "independent"}))

					want = append(want, "independent")
				}

				parent.Children = []fixture.Node{{Name: "child"}}

				if name != "nested root only" {
					require.NoError(t, ant.Add(ctx, app, &parent.Children[0]))
				}

				if name == "child first" {
					require.NoError(t, ant.Add(ctx, app, root))
				}

				parent.Children = append(parent.Children, fixture.Node{Name: "other"})

				require.NoError(t, app.SaveChanges(ctx))
				names, err := ant.Pluck(ctx, db.Nodes.AllRows(), &fixture.Nodes.Name)
				require.NoError(t, err)
				require.ElementsMatch(t, want, names)
				require.Equal(t, &parent.ID, parent.Children[0].ParentID)
			})
		})
	}
}

func TestSaveChanges(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		app := fixture.OpenApp(t, target)
		alice := fixture.SeedUsers(t, app, "Alice", 30)[0]
		user, err := app.Users.Find(t.Context(), alice.ID)
		require.NoError(t, err)

		user.Age++
		user.Bio = new("Gopher since 2012")

		require.NoError(t, app.SaveChanges(t.Context()))

		var (
			age int
			bio string
		)
		require.NoError(
			t,
			target.DB.QueryRowContext(t.Context(), "SELECT age, bio FROM users").Scan(&age, &bio),
		)

		require.Equal(t, 31, age)
		require.Equal(t, "Gopher since 2012", bio)
	})
}

func TestSaveChangesWritesZeroValues(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		app := fixture.OpenApp(t, target)
		alice := fixture.SeedUsers(t, app, "Alice", 30)[0]
		user, err := app.Users.Find(t.Context(), alice.ID)
		require.NoError(t, err)

		user.Age = 0

		require.NoError(t, app.SaveChanges(t.Context()))

		var age int
		require.NoError(
			t,
			target.DB.QueryRowContext(t.Context(), "SELECT age FROM users").Scan(&age),
		)

		require.Zero(t, age)
	})
}

func TestNoTrackingIsNotSaved(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		app := fixture.OpenApp(t, target)
		fixture.SeedUsers(t, app, "Alice", 30)

		user, err := app.Users.NoTracking().
			Where(ant.Eq(&fixture.Users.Name, "Alice")).
			First(t.Context())
		require.NoError(t, err)

		user.Age = 99

		require.NoError(t, app.SaveChanges(t.Context()))

		var age int
		require.NoError(
			t,
			target.DB.QueryRowContext(t.Context(), "SELECT age FROM users").Scan(&age),
		)

		require.Equal(t, 30, age)
	})
}

func TestInsertGraph(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		app := fixture.OpenApp(t, target)

		alice := &fixture.User{
			Name:  "Alice",
			Email: "alice@example.com",
			Age:   30,
			Posts: []fixture.Post{{Title: "Hello"}, {Title: "Draft ideas"}},
		}
		require.NoError(t, app.Users.Insert(t.Context(), alice))
		require.Equal(t, alice.ID, alice.Posts[0].UserID)
		require.Equal(t, 2, fixture.CountRows(t, target.DB, "posts"))
	})
}

// Line is in a table named like a type PostgreSQL has built in.
type Line struct {
	ID       int64
	Quantity int
}

func (Line) Configure(b *ant.ModelBuilder[Line]) { b.Table("line") }

// Lines is Line's probe.
var Lines = ant.Fields[Line]()

type lineDB struct {
	ant.Context
	Lines ant.Table[Line]
}

// Rows written together take the types of the table's columns, not those of the
// built-in type that shares its name (#625).
func TestSaveChangesInTableNamedLikeType(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		db, err := ant.Wrap[lineDB](target.Dialect, target.DB, ant.WithTracking(true))
		require.NoError(t, err)
		require.NoError(t, db.EnsureCreated(t.Context()))

		lines := []*Line{{Quantity: 1}, {Quantity: 2}}
		require.NoError(t, db.Lines.Insert(t.Context(), lines...))

		lines[0].Quantity = 10
		lines[1].Quantity = 20

		require.NoError(t, db.SaveChanges(t.Context()))

		saved, err := db.Lines.NoTracking().OrderBy(&Lines.ID).All(t.Context())
		require.NoError(t, err)
		require.Len(t, saved, 2)
		require.Equal(t, 10, saved[0].Quantity)
		require.Equal(t, 20, saved[1].Quantity)
	})
}

// Every type the server has built in is one the dialect knows, so that a new
// PostgreSQL version that adds one is noticed. A name that fails here goes into
// builtinTypes in dialect/builtin_types.go (#625).
func TestBuiltinTypesAreKnown(t *testing.T) {
	testdb.ForOnly(t, []string{"postgres"}, func(t *testing.T, target testdb.Target) {
		rows, err := target.DB.QueryContext(
			t.Context(),
			"SELECT typname FROM pg_type WHERE typnamespace = 'pg_catalog'::regnamespace ORDER BY typname",
		)
		require.NoError(t, err)

		defer rows.Close()

		var types, unknown []string

		for rows.Next() {
			var name string

			require.NoError(t, rows.Scan(&name))

			table := &qb.TableRef{Name: name}
			sql, _, err := target.Dialect.Render(&qb.Update{
				Table: table,
				Set:   []qb.Assignment{{Column: "id", Value: qb.Column{Alias: "r", Name: "a"}}},
				From: &qb.Source{
					Alias: "r",
					Values: &qb.Values{
						Columns: []string{"a"},
						Rows:    [][]qb.Expr{{qb.Param{Value: 1}}},
						Like:    table,
						Of:      []string{"id"},
					},
				},
				Where: []qb.Cond{qb.Compare{
					Left:  qb.Column{Name: "id"},
					Op:    qb.OpEq,
					Right: qb.Column{Alias: "r", Name: "a"},
				}},
			})
			require.NoError(t, err)

			types = append(types, name)

			if strings.Contains(sql, "NULL::") {
				unknown = append(unknown, name)
			}
		}

		require.NoError(t, rows.Err())
		require.NotEmpty(t, types)
		require.Empty(t, unknown, "types of pg_catalog that dialect/builtin_types.go does not list")
	})
}
