package benchmarks

import (
	"fmt"
	"testing"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/dialect/sqlite"
	"github.com/skudra-go/ant/tests/conformance/fixture"
)

func BenchmarkAdd(b *testing.B) {
	ctx := b.Context()

	const dsn = "file::memory:?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate"

	users, err := ant.Open[fixture.AppDB](ctx, sqlite.Dialect, dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer users.Close()

	tree, err := ant.Open[fixture.NodeDB](ctx, sqlite.Dialect, dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer tree.Close()

	for _, n := range []int{1000, 2000, 4000, 8000, 16000, 20000} {
		b.Run(fmt.Sprintf("usersWithTenPosts/%d", n), func(b *testing.B) {
			rows := make([]fixture.User, n)
			for i := range rows {
				rows[i].Posts = make([]fixture.Post, 10)
			}

			for b.Loop() {
				b.StopTimer()

				db := ant.Session(users)

				b.StartTimer()

				for i := range rows {
					if err := ant.Add(ctx, db, &rows[i]); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}

	for _, n := range []int{1000, 2000, 4000, 8000, 16000, 20000} {
		b.Run(fmt.Sprintf("posts/%d", n), func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()

				db := ant.Session(users)

				posts := make([]fixture.Post, n)
				for i := range posts {
					id := int64(i + 1)
					user := &fixture.User{}
					user.ID = id

					if err := ant.Attach(ctx, db, user); err != nil {
						b.Fatal(err)
					}

					posts[i].UserID = id
				}

				b.StartTimer()

				for i := range posts {
					if err := ant.Add(ctx, db, &posts[i]); err != nil {
						b.Fatal(err)
					}
				}
			}
		})

		b.Run(fmt.Sprintf("nodes/%d", n), func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()

				db := ant.Session(tree)
				nodes := make([]fixture.Node, n)

				b.StartTimer()

				for i := range nodes {
					if err := ant.Add(ctx, db, &nodes[i]); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
