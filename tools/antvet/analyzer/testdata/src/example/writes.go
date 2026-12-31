package example

import (
	"context"

	"github.com/skudra-go/ant"
)

// UpdateMany writes the fields it names to rows of its table's model.
func updateMany(ctx context.Context, users *ant.Table[User], repo Repo[User], rows []*User) {
	refs := []ant.FieldRef{ant.F(&P.UserID)}

	users.UpdateMany(ctx, rows, ant.F(&U.Name), ant.F(&U.Age))
	users.UpdateMany(ctx, rows, refs...)

	users.UpdateMany(ctx, rows, ant.F(&P.UserID))                     // want `UpdateMany on a field of Post in a query of User`
	users.UpdateMany(ctx, rows, ant.F(&U.Name), ant.F(&P.UserID))     // want `UpdateMany on a field of Post in a query of User`
	repo.UpdateMany(ctx, rows, ant.F(&P.UserID))                      // want `UpdateMany on a field of Post in a query of User`
	(*ant.Table[User]).UpdateMany(users, ctx, rows, ant.F(&P.UserID)) // want `UpdateMany on a field of Post in a query of User`
}

// A conflict names columns of the table it is written to. Its type does not say
// which that is, so it is judged where it is an argument of the insert.
func conflicts(
	ctx context.Context,
	users *ant.Table[User],
	posts *ant.Table[Post],
	u *User,
	rows []*User,
) {
	users.Upsert(ctx, u, ant.OnConflict(&U.ID))
	users.Upsert(ctx, u, ant.OnConflict(&U.ID).And(ant.F(&U.Name)).DoNothing())
	users.Upsert(ctx, u, ant.OnConflict(&U.ID).DoUpdate(ant.F(&U.Name)).Set(ant.Set(&U.Age, 1)))
	users.InsertMany(ctx, rows, ant.BatchSize(10), ant.WithConflict(ant.OnConflict(&U.ID)))

	// A conflict held in a variable may be for any table.
	onPost := ant.OnConflict(&P.ID)
	posts.Upsert(ctx, &Post{}, onPost)
	users.Upsert(ctx, u, onPost)
	users.Upsert(ctx, u, onPost.DoUpdate(ant.F(&P.UserID))) // want `DoUpdate on a field of Post in a query of User`

	users.Upsert(ctx, u, ant.OnConflict(&P.ID))                                                      // want `ant.OnConflict on a field of Post in a query of User`
	users.Upsert(ctx, u, (ant.OnConflict(&P.ID)).DoNothing())                                        // want `ant.OnConflict on a field of Post in a query of User`
	users.Upsert(ctx, u, ant.OnConflict(&U.ID).And(ant.F(&P.UserID)))                                // want `And on a field of Post in a query of User`
	users.Upsert(ctx, u, ant.OnConflict(&U.ID).DoUpdate(ant.F(&P.UserID)))                           // want `DoUpdate on a field of Post in a query of User`
	users.Upsert(ctx, u, ant.OnConflict(&U.ID).DoUpdate(ant.F(&P.UserID)).DoNothing())               // want `DoUpdate on a field of Post in a query of User`
	users.Upsert(ctx, u, ant.OnConflict(&U.ID).Set(ant.Set(&P.UserID, 1)))                           // want `ant.Set on a field of Post in a query of User`
	users.Upsert(ctx, u, ant.OnConflict(&U.ID).Set(ant.Inc(&P.UserID, 1)))                           // want `ant.Inc on a field of Post in a query of User`
	(*ant.Table[User]).Upsert(users, ctx, u, ant.OnConflict(&P.ID))                                  // want `ant.OnConflict on a field of Post in a query of User`
	users.InsertMany(ctx, rows, ant.BatchSize(10), ant.WithConflict(ant.OnConflict(&P.ID)))          // want `ant.OnConflict on a field of Post in a query of User`
	users.InsertFrom(ctx, ant.Project[User](posts.Where()), ant.WithConflict(ant.OnConflict(&P.ID))) // want `ant.OnConflict on a field of Post in a query of User`
}

// A merge writes columns of its target, from values and on conditions that may
// name its source too.
func merges(ctx context.Context, users *ant.Table[User], posts *ant.Table[Post]) {
	on := ant.EqCol(&U.ID, &P.UserID)

	ant.Merge(users, posts.Where(), on).
		WhenMatchedIf(ant.Gt(&P.UserID, 1), ant.SetExpr(&U.ID, ant.Col(&P.UserID))).
		WhenMatchedIf(ant.Exists(posts.Where(ant.Gt(&U.Age, 1))), ant.Set(&U.Age, 1)).
		WhenNotMatched(ant.Into(&U.ID, &P.UserID), ant.IntoExpr(&U.Name, ant.Col(&P.ID))).
		Exec(ctx)

	ant.Merge(users, posts.Where(), on).WhenMatched(ant.Set(&P.UserID, 1))                          // want `ant.Set on a field of Post in a query of User`
	ant.Merge(users, posts.Where(), on).WhenMatched(ant.SetExpr(&P.UserID, ant.Col(&U.ID)))         // want `ant.SetExpr on a field of Post in a query of User`
	ant.Merge(users, posts.Where(), on).WhenMatchedIf(ant.Gt(&U.Age, 1), ant.Set(&P.UserID, 1))     // want `ant.Set on a field of Post in a query of User`
	ant.Merge(users, posts.Where(), on).WhenNotMatched(ant.Into(&P.UserID, &U.ID))                  // want `ant.Into on a field of Post in a query of User`
	ant.Merge(users, posts.Where(), on).WhenNotMatched(ant.IntoExpr(&P.UserID, ant.Col(&P.UserID))) // want `ant.IntoExpr on a field of Post in a query of User`

	held := ant.Merge(users, posts.Where(), on)
	held.WhenMatched(ant.Set(&P.UserID, 1)) // want `ant.Set on a field of Post in a query of User`
}

// InTuples is judged as the other conditions are, for each field of its list.
func tuples(ctx context.Context, users *ant.Table[User], posts *ant.Table[Post]) {
	refs := []ant.FieldRef{ant.F(&P.ID)}

	users.Where(ant.InTuples([]ant.FieldRef{ant.F(&U.ID), ant.F(&U.Name)}, []any{1, "x"})).All(ctx)
	users.Where(ant.InTuples(refs, []any{"x"})).All(ctx)
	users.Where(ant.Exists(posts.Where(ant.InTuples([]ant.FieldRef{ant.F(&U.ID)}, []any{1})))).All(ctx)

	users.Where(ant.InTuples([]ant.FieldRef{ant.F(&P.ID)}, []any{"x"})).All(ctx)                           // want `condition on Post in a query of User`
	users.Where(ant.Not(ant.InTuples([]ant.FieldRef{ant.F(&U.ID), ant.F(&P.ID)}, []any{1, "x"}))).All(ctx) // want `condition on Post in a query of User`
}

// A write to a model a type parameter stands for is judged once instantiated.
func openWrites[T any](ctx context.Context, table *ant.Table[T], posts *ant.Table[Post], e *T) {
	table.UpdateMany(ctx, []*T{e}, ant.F(&P.UserID))
	table.Upsert(ctx, e, ant.OnConflict(&P.ID))
	ant.Merge(table, posts.Where()).WhenMatched(ant.Set(&P.UserID, 1))
}
