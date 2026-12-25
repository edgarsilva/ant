package developer_tooling

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/dialect"
	"github.com/skudra-go/ant/qb"
	"github.com/skudra-go/ant/tests/features/fixture"
)

func TestLogging(t *testing.T) {
	fixture.Each(t, func(t *testing.T, target fixture.Target) {
		ctx := t.Context()

		var out bytes.Buffer

		logger := slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))

		t.Run("statements log at debug, without values", func(t *testing.T) {
			out.Reset()

			db := fixture.Open[fixture.AppDB](t, target, ant.WithLogger(logger))
			_, err := db.Users.Where(ant.Eq(&Users.Name, "secret-value")).All(ctx)
			require.NoError(t, err)
			require.Contains(t, out.String(), "level=DEBUG")
			require.Contains(t, out.String(), "SELECT")

			require.NotContains(
				t,
				out.String(),
				"secret-value",
				"values stay out of logs by default",
			)
		})

		t.Run("statements log their row count", func(t *testing.T) {
			out.Reset()

			db := fixture.Open[fixture.AppDB](t, target, ant.WithLogger(logger))
			fixture.Seed(t, db)
			out.Reset()

			_, err := db.Users.All(ctx)
			require.NoError(t, err)
			require.Contains(t, out.String(), "rows=3")
		})

		t.Run("LogValues opts in", func(t *testing.T) {
			out.Reset()

			db := fixture.Open[fixture.AppDB](t, target, ant.WithLogger(logger, ant.LogValues()))
			_, err := db.Users.Where(ant.Eq(&Users.Name, "visible-value")).All(ctx)
			require.NoError(t, err)
			require.Contains(t, out.String(), "visible-value")
		})

		// A nullable column is a pointer field, and a pointer's address says
		// nothing, so LogValues shows what it points at.
		t.Run("LogValues shows what a pointer holds", func(t *testing.T) {
			out.Reset()

			db := fixture.Open[fixture.AppDB](t, target, ant.WithLogger(logger, ant.LogValues()))
			bio := "pointed-at-bio"
			require.NoError(
				t,
				db.Users.Insert(ctx, &fixture.User{Name: "p", Email: "p@x", Bio: &bio}),
			)

			require.NoError(t, db.Users.Insert(ctx, &fixture.User{Name: "n", Email: "n@x"}))

			_, err := db.Users.Where(ant.Eq(&Users.Bio, &bio)).All(ctx)
			require.NoError(t, err)
			require.Contains(t, out.String(), "pointed-at-bio")
			require.NotContains(t, out.String(), "0x", "no address is logged")
		})

		t.Run("failures log at error", func(t *testing.T) {
			out.Reset()

			db := fixture.Open[fixture.AppDB](t, target, ant.WithLogger(logger))
			_, err := ant.Raw[any](db, `SELEC`).Exec(ctx)
			require.Error(t, err)
			require.Contains(t, out.String(), "level=ERROR")
		})

		t.Run("slow statements log at warning", func(t *testing.T) {
			out.Reset()

			db := fixture.Open[fixture.AppDB](
				t,
				target,
				ant.WithLogger(logger, ant.SlowThreshold(time.Nanosecond)),
			)

			// A statement can take less than one tick of the clock on Windows, and
			// then no time at all, so run it until one takes some.
			for range 10_000 {
				_, err := db.Users.All(ctx)
				require.NoError(t, err)

				if strings.Contains(out.String(), "level=WARN") {
					return
				}
			}

			t.Fatal("no statement logged at warning")
		})
	})
}

func TestDevelopmentLogging(t *testing.T) {
	fixture.Each(t, func(t *testing.T, target fixture.Target) {
		ctx := t.Context()

		var (
			out   bytes.Buffer
			level slog.LevelVar
		)
		level.Set(slog.LevelDebug)

		db := fixture.Open[fixture.AppDB](t, target, ant.WithDevelopmentLogger(&out, &level))
		out.Reset()

		_, err := ant.Raw[string](db, "SELECT ? /* kept: ? */", "private-value").All(ctx)
		require.NoError(t, err)

		line := out.String()
		require.Regexp(t, `logging_test\.go:\d+`, line)
		require.Contains(t, line, "ms")
		require.Contains(t, line, "rows:1")
		require.Contains(t, line, "SELECT "+target.Dialect.Placeholder(1)+" /* kept: ? */")
		require.NotContains(t, line, "private-value")
		require.NotContains(t, line, "\x1b")
		require.Equal(t, 1, strings.Count(line, "\n"))

		level.Set(slog.LevelWarn)
		out.Reset()

		_, err = ant.Raw[int](db, "SELECT 1").All(ctx)
		require.NoError(t, err)
		require.Empty(t, out.String())

		_, err = ant.Raw[any](db, "SELEC").Exec(ctx)
		require.Error(t, err)
		require.Contains(t, out.String(), "ERROR "+ant.SafeErrorText(err))

		var dev bytes.Buffer

		session := ant.Session(db, ant.WithDevelopmentLogger(&dev, nil, ant.LogValues()))
		text := "O'Reilly?"
		_, err = ant.Raw[string](
			session,
			"SELECT COALESCE(?, ?)",
			&text,
			qb.Secret{V: "hidden-value"},
		).All(ctx)
		require.NoError(t, err)
		require.Contains(t, dev.String(), "'O''Reilly?'")
		require.Contains(t, dev.String(), "[redacted]")
		require.NotContains(t, dev.String(), "hidden-value")

		dev.Reset()

		_, err = ant.Raw[string](session, "SELECT ?", "a\nb\x1b[31m").All(ctx)
		require.NoError(t, err)
		require.Contains(t, dev.String(), `a\nb\x1b[31m`)
		require.Equal(t, 1, strings.Count(dev.String(), "\n"))

		dev.Reset()

		secret := sql.Null[any]{V: qb.Secret{V: "hidden-value"}, Valid: true}
		values, err := ant.Raw[string](session, "SELECT ?", secret).All(ctx)
		require.NoError(t, err)
		require.Equal(t, []string{"hidden-value"}, values)
		require.Contains(t, dev.String(), "SELECT [redacted]")
		require.NotContains(t, dev.String(), "hidden-value")

		dev.Reset()

		_, err = ant.Raw[any](session, "SELEC ?", secret).Exec(ctx)
		require.Error(t, err)
		require.Contains(t, dev.String(), "ERROR "+ant.SafeErrorText(err))
		require.NotContains(t, dev.String(), "hidden-value")

		dev.Reset()

		_, err = ant.Raw[string](session, "SELECT ?", unboundString("unconverted-value")).All(ctx)
		require.Error(t, err)
		require.Contains(t, dev.String(), "SELECT "+target.Dialect.Placeholder(1))
		require.NotContains(t, dev.String(), "unconverted-value")
	})
}

type unboundString string

func (v unboundString) Value() (driver.Value, error) { return nil, errors.New(string(v)) }

func TestDevelopmentLoggingSharedOption(t *testing.T) {
	fixture.Each(t, func(t *testing.T, target fixture.Target) {
		var out bytes.Buffer

		option := ant.WithDevelopmentLogger(&out, nil)
		first := fixture.Open[fixture.AppDB](t, target, option)
		second := fixture.Open[fixture.AppDB](t, target, option)

		const statements = 8

		ctx := t.Context()
		errs := make(chan error, statements)

		var running sync.WaitGroup

		for i := range statements {
			db := first

			if i%2 == 1 {
				db = second
			}

			running.Go(func() {
				_, err := ant.Raw[int](db, "SELECT 1").All(ctx)
				errs <- err
			})
		}

		running.Wait()
		close(errs)

		for err := range errs {
			require.NoError(t, err)
		}

		lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		require.Len(t, lines, statements)

		for _, line := range lines {
			require.True(t, strings.HasSuffix(line, "rows:1 SELECT 1"), "%q", line)
		}
	})
}

func TestDevelopmentLoggingSlow(t *testing.T) {
	fixture.Each(t, func(t *testing.T, target fixture.Target) {
		var out bytes.Buffer

		db := fixture.Open[fixture.AppDB](
			t,
			target,
			ant.WithDevelopmentLogger(&out, slog.LevelWarn, ant.SlowThreshold(time.Nanosecond)),
		)

		for range 10_000 {
			out.Reset()

			_, err := db.Users.Where(ant.Eq(&Users.ID, 0)).All(t.Context())
			require.NoError(t, err)

			if out.Len() > 0 {
				require.Contains(t, out.String(), " SLOW rows:0 SELECT ")

				return
			}
		}

		t.Fatal("no slow statement was logged")
	})
}

// ToSQL shows a query's statement.
func TestInspection(t *testing.T) {
	fixture.Run(t, func(t *testing.T, db *fixture.AppDB) {
		q := db.Users.Where(ant.Gt(&Users.Age, 18)).OrderBy(&Users.Name).Limit(5)

		text, args, err := q.ToSQL()
		require.NoError(t, err)

		// Each database writes its own quotes and placeholders.
		d := db.Dialect()
		require.Contains(
			t,
			text,
			"WHERE "+d.Quote("users")+"."+d.Quote("age")+" > "+d.Placeholder(1)+
				" ORDER BY "+d.Quote("users")+"."+d.Quote("name"),
		)

		// SQL Server pages with OFFSET ... FETCH, which binds the offset too.
		require.Equal(t, 18, args[0])
		require.Equal(t, 5, args[len(args)-1])

		x := 1
		//antvet:ignore not a probe, on purpose: the test checks the error
		_, _, err = db.Users.Where(ant.Gt(&x, 0)).ToSQL()
		require.ErrorIs(t, err, ant.ErrNotProbe)
	})
}

// Explain returns the database's plan for a query.
func TestExplain(t *testing.T) {
	fixture.Each(t, func(t *testing.T, target fixture.Target) {
		fixture.Lacks(t, target, dialect.ExplainPlan)

		db := fixture.Open[fixture.AppDB](t, target)
		q := db.Users.Where(ant.Gt(&Users.Age, 18)).OrderBy(&Users.Name).Limit(5)

		plan, err := q.Explain(t.Context())
		require.NoError(t, err)
		require.Contains(t, plan, "users")
	})
}
