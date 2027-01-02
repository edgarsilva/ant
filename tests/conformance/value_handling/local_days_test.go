package value_handling

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/internal/testdb"
	"github.com/skudra-go/ant/internal/track"
)

// requireDay checks that the one value query reads, past ant, is 2 January 2026,
// with no clock where the database keeps a date as text.
func requireDay(t *testing.T, target testdb.Target, query string) {
	t.Helper()

	var stored any

	require.NoError(t, target.DB.QueryRowContext(t.Context(), query).Scan(&stored), query)

	switch v := stored.(type) {
	case time.Time:
		stored = v.Format("2006-01-02 15:04:05")
	case []byte:
		stored = string(v)
	}

	day, clock, _ := strings.Cut(stored.(string), " ")
	require.Equal(t, "2026-01-02", day, query)
	require.True(t, clock == "" || strings.HasPrefix(clock, "00:00:00"), "%s: %v", query, stored)
}

// Trip has the shapes a date is held in.
type Trip struct {
	ID    int64
	Day   time.Time
	Maybe *time.Time
	Opt   sql.Null[time.Time]
	Old   sql.NullTime
}

func (Trip) Configure(b *ant.ModelBuilder[Trip]) {
	b.Key(&Trips.ID).NotGenerated()
	b.Column(&Trips.Day).Type("date")
	b.Column(&Trips.Maybe).Type("date")
	b.Column(&Trips.Opt).Type("date").Sensitive()
	b.Column(&Trips.Old).Type("DATE")
}

var Trips = ant.Fields[Trip]()

// Holiday is keyed by its day.
type Holiday struct {
	Day    time.Time
	Name   string
	Visits []Visit
}

func (Holiday) Configure(b *ant.ModelBuilder[Holiday]) {
	b.Key(&Holidays.Day).NotGenerated()
	b.Column(&Holidays.Day).Type("date")
	b.HasMany(&Holidays.Visits).ForeignKey(&Visits.HolidayDay)
}

var Holidays = ant.Fields[Holiday]()

// Visit belongs to a Holiday.
type Visit struct {
	ID         int64
	HolidayDay time.Time
	Holiday    *Holiday
}

func (Visit) Configure(b *ant.ModelBuilder[Visit]) {
	b.Column(&Visits.HolidayDay).Type("date")
	b.BelongsTo(&Visits.Holiday).ForeignKey(&Visits.HolidayDay)
}

var Visits = ant.Fields[Visit]()

type TripDB struct {
	ant.Context
	Trips    ant.Table[Trip]
	Holidays ant.Table[Holiday]
	Visits   ant.Table[Visit]
}

func openTrips(t *testing.T, target testdb.Target, options ...ant.Option) *TripDB {
	t.Helper()

	db, err := ant.Open[TripDB](t.Context(), target.Dialect, target.DSN, options...)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, db.EnsureCreated(t.Context()))

	return db
}

func newTrip(id int64, day time.Time) *Trip {
	return &Trip{
		ID:    id,
		Day:   day,
		Maybe: &day,
		Opt:   sql.Null[time.Time]{V: day, Valid: true},
		Old:   sql.NullTime{Time: day, Valid: true},
	}
}

// A date column holds the day a time shows, on every database and whichever call
// writes it, and a condition with any time of that day finds the row (#765).
func TestLocalDays(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()

		db := openTrips(t, target)
		columns := []string{"day", "maybe", "opt", "old"}
		midnight := time.Date(2026, 1, 2, 0, 0, 0, 0, east)
		evening := time.Date(2026, 1, 2, 22, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60))

		// stored checks the row past ant, and gives it another day for the next write.
		stored := func(t *testing.T) {
			t.Helper()

			for _, column := range columns {
				requireDay(t, target, "SELECT "+column+" FROM trips WHERE id = 1")
			}

			_, err := target.DB.ExecContext(
				ctx,
				"UPDATE trips SET day = '2001-01-01', maybe = NULL, opt = NULL, old = NULL",
			)
			require.NoError(t, err)
		}

		for name, day := range map[string]time.Time{"midnight": midnight, "evening": evening} {
			t.Run(name, func(t *testing.T) {
				_, err := db.Trips.Where(ant.Gt(&Trips.ID, 0)).Delete(ctx)
				require.NoError(t, err)

				trip := newTrip(1, day)
				sets := []ant.Assignment{
					ant.Set(&Trips.Day, trip.Day),
					ant.Set(&Trips.Maybe, trip.Maybe),
					ant.Set(&Trips.Opt, trip.Opt),
					ant.Set(&Trips.Old, trip.Old),
				}

				require.NoError(t, db.Trips.Insert(ctx, newTrip(1, day)))
				stored(t)

				if target.Name != "sqlserver" { // it has ant.Merge, which writes what Set does
					_, err = db.Trips.Upsert(ctx, newTrip(1, day), ant.OnConflict(&Trips.ID))
					require.NoError(t, err)
					stored(t)
				}

				_, err = db.Trips.Where(ant.Eq(&Trips.ID, int64(1))).Update(ctx, sets...)
				require.NoError(t, err)
				stored(t)

				_, err = db.Trips.UpdateMany(
					ctx,
					[]*Trip{newTrip(1, day)},
					ant.F(&Trips.Day),
					ant.F(&Trips.Maybe),
					ant.F(&Trips.Opt),
					ant.F(&Trips.Old),
				)
				require.NoError(t, err)
				stored(t)

				tracked := openTrips(t, target, ant.WithTracking(true))
				row, err := tracked.Trips.Find(ctx, int64(1))
				require.NoError(t, err)

				*row = *newTrip(1, day)

				require.NoError(t, tracked.SaveChanges(ctx))
				stored(t)

				_, err = db.Trips.Where(ant.Eq(&Trips.ID, int64(1))).Delete(ctx)
				require.NoError(t, err)
				_, err = db.Trips.InsertMany(ctx, []*Trip{newTrip(1, day), newTrip(2, day)})
				require.NoError(t, err)

				for cond, where := range map[string]ant.Cond{
					"Eq":         ant.Eq(&Trips.Day, day),
					"Eq pointer": ant.Eq(&Trips.Maybe, &day),
					"Eq hidden":  ant.Eq(&Trips.Opt, trip.Opt),
					"Eq another time of the day": ant.Eq(
						&Trips.Day,
						time.Date(2026, 1, 2, 12, 0, 0, 0, east),
					),
					"In":         ant.In(&Trips.Day, day, day.AddDate(0, 0, 5)),
					"Between":    ant.Between(&Trips.Day, day, day),
					"Gte":        ant.Gte(&Trips.Old, trip.Old),
					"Lte":        ant.Lte(&Trips.Day, day),
					"expression": ant.Col(&Trips.Day).Eq(day),
					"Coalesce":   ant.Coalesce(&Trips.Maybe, &day).Eq(&day),
				} {
					n, err := db.Trips.Where(where).Count(ctx)
					require.NoError(t, err, cond)
					require.EqualValues(t, 2, n, cond)
				}

				back, err := db.Trips.NoTracking().Find(ctx, int64(1))
				require.NoError(t, err)
				require.Equal(t, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), back.Day)
				stored(t)
			})
		}
	})
}

// updateCount counts the UPDATE statements a context sends.
type updateCount struct{ n int }

func (c *updateCount) Before(ctx context.Context, s *ant.Statement) (context.Context, error) {
	if strings.HasPrefix(s.SQL, "UPDATE") {
		c.n++
	}

	return ctx, nil
}

func (*updateCount) After(context.Context, *ant.Statement, ant.Outcome) {}

// A tracked date has changed when the day it shows has, though it is the same
// instant in another zone, and has not when only its clock has (#917).
func TestTrackedDayInAnotherZone(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		third := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
		second := third.In(time.FixedZone("UTC-5", -5*60*60))
		noon := time.Date(2026, 1, 2, 12, 0, 0, 0, east)

		for name, load := range map[string]func(context.Context, *TripDB) ([]*Trip, error){
			"one by one": func(ctx context.Context, db *TripDB) ([]*Trip, error) {
				one, err := db.Trips.Find(ctx, int64(1))
				if err != nil {
					return nil, err
				}

				two, err := db.Trips.Find(ctx, int64(2))

				return []*Trip{one, two}, err
			},
			"at once": func(ctx context.Context, db *TripDB) ([]*Trip, error) {
				return db.Trips.OrderBy(&Trips.ID).All(ctx)
			},
		} {
			for field, set := range map[string]func(*Trip, time.Time){
				"day":   func(trip *Trip, at time.Time) { trip.Day = at },
				"maybe": func(trip *Trip, at time.Time) { trip.Maybe = &at },
				"opt":   func(trip *Trip, at time.Time) { trip.Opt.V = at },
				"old":   func(trip *Trip, at time.Time) { trip.Old.Time = at },
			} {
				t.Run(name+"/"+field, func(t *testing.T) {
					ctx := t.Context()
					writes := &updateCount{}
					db := openTrips(
						t,
						target,
						ant.WithTracking(true),
						ant.WithInterceptor(writes),
					)

					plain := openTrips(t, target)

					_, err := plain.Trips.Where(ant.Gt(&Trips.ID, 0)).Delete(ctx)
					require.NoError(t, err)

					stored := make([]*Trip, track.PostponeMin)
					for i := range stored {
						stored[i] = newTrip(int64(i+1), third)
					}

					_, err = plain.Trips.InsertMany(ctx, stored)
					require.NoError(t, err)

					trips, err := load(ctx, db)
					require.NoError(t, err)
					require.GreaterOrEqual(t, len(trips), 2)

					set(trips[1], second)
					require.NoError(t, db.SaveChanges(ctx))
					requireDay(t, target, "SELECT "+field+" FROM trips WHERE id = 2")
					require.Equal(t, 1, writes.n)

					set(trips[1], noon)
					require.NoError(t, db.SaveChanges(ctx))
					require.Equal(t, 1, writes.n, "the same day at another time")
				})
			}
		}
	})
}

// Closure holds several days in one column, which only PostgreSQL has.
type Closure struct {
	ID   int64
	Days []time.Time
}

func (Closure) Configure(b *ant.ModelBuilder[Closure]) {
	b.Column(&Closures.Days).Type("date[]")
}

var Closures = ant.Fields[Closure]()

type ClosureDB struct {
	ant.Context
	Closures ant.Table[Closure]
}

// The days of an array compare as a single one does (#917).
func TestTrackedDaysInAnArray(t *testing.T) {
	testdb.ForOnly(t, []string{"postgres"}, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		writes := &updateCount{}

		db, err := ant.Open[ClosureDB](ctx, target.Dialect, target.DSN, ant.WithInterceptor(writes))
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		require.NoError(t, db.EnsureCreated(ctx))

		third := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)

		stored := make([]*Closure, track.PostponeMin)
		for i := range stored {
			stored[i] = &Closure{Days: []time.Time{third}}
		}

		_, err = db.Closures.InsertMany(ctx, stored)
		require.NoError(t, err)

		session := ant.Session(db)
		closures, err := session.Closures.OrderBy(&Closures.ID).All(ctx)
		require.NoError(t, err)
		require.Len(t, closures, len(stored))
		require.NotSame(t, stored[0], closures[0])

		closures[0].Days[0] = third.In(time.FixedZone("UTC-5", -5*60*60))

		require.NoError(t, session.SaveChanges(ctx))
		requireDay(t, target, "SELECT days[1] FROM closures ORDER BY id LIMIT 1")
		require.Equal(t, 1, writes.n)

		closures[0].Days[0] = time.Date(2026, 1, 2, 12, 0, 0, 0, east)

		require.NoError(t, session.SaveChanges(ctx))
		require.Equal(t, 1, writes.n, "the same day at another time")
	})
}

// A date that is NULL has not changed when the time left in it has (#917).
func TestTrackedNullDayKeepsNoTime(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		writes := &updateCount{}
		db := openTrips(t, target, ant.WithInterceptor(writes))
		third := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
		require.NoError(t, db.Trips.Insert(ctx, newTrip(1, third)))

		session := ant.Session(db)
		trip, err := session.Trips.Find(ctx, int64(1))
		require.NoError(t, err)

		trip.Opt.Valid, trip.Old.Valid = false, false

		require.NoError(t, session.SaveChanges(ctx))
		require.Equal(t, 1, writes.n)

		trip.Opt.V = third.In(time.FixedZone("UTC-5", -5*60*60))
		trip.Old.Time = third.AddDate(0, 0, 5)

		require.NoError(t, session.SaveChanges(ctx))
		require.Equal(t, 1, writes.n)

		trip.Opt.Valid = true

		require.NoError(t, session.SaveChanges(ctx))
		require.Equal(t, 2, writes.n)
		requireDay(t, target, "SELECT opt FROM trips")
	})
}

// UTCDay stores the day a time is in UTC, which is not always the day it shows.
type UTCDay struct{ time.Time }

func (d UTCDay) Value() (driver.Value, error) { return d.UTC().Format(time.DateOnly), nil }

func (d *UTCDay) Scan(src any) error { return scanDay(&d.Time, src) }

// HeldClock gives its time in the zone it is held in, for the driver to convert.
type HeldClock struct{ At time.Time }

func (d HeldClock) Value() (driver.Value, error) { return d.At, nil }

func (d *HeldClock) Scan(src any) error { return scanDay(&d.At, src) }

// ShownDay stores the day a time shows.
type ShownDay struct{ time.Time }

func (d ShownDay) Value() (driver.Value, error) { return d.Format(time.DateOnly), nil }

func (d *ShownDay) Scan(src any) error { return scanDay(&d.Time, src) }

// OptionalDay is built on sql.NullTime, whose methods it has.
type OptionalDay struct{ sql.NullTime }

func scanDay(to *time.Time, src any) error {
	switch v := src.(type) {
	case time.Time:
		*to = v

		return nil
	case []byte:
		return scanDay(to, string(v))
	case string:
		day, err := time.Parse(time.DateOnly, v[:len(time.DateOnly)])
		*to = day

		return err
	}

	return fmt.Errorf("a day from %T", src)
}

// Deadline holds days in types that convert themselves.
type Deadline struct {
	ID    int64
	UTC   UTCDay
	Maybe *UTCDay
	Clock HeldClock
	Shown ShownDay
	Opt   OptionalDay
}

func (Deadline) Configure(b *ant.ModelBuilder[Deadline]) {
	b.Key(&Deadlines.ID).NotGenerated()
	b.Column(&Deadlines.UTC).Type("date")
	b.Column(&Deadlines.Maybe).Type("date")
	b.Column(&Deadlines.Clock).Type("date")
	b.Column(&Deadlines.Shown).Type("date")
	b.Column(&Deadlines.Opt).Type("date")
}

var Deadlines = ant.Fields[Deadline]()

// Roster is keyed by a day that converts itself.
type Roster struct {
	Day  UTCDay
	Name string
}

func (Roster) Configure(b *ant.ModelBuilder[Roster]) {
	b.Key(&Rosters.Day).NotGenerated()
	b.Column(&Rosters.Day).Type("date")
}

var Rosters = ant.Fields[Roster]()

type DeadlineDB struct {
	ant.Context
	Deadlines ant.Table[Deadline]
	Rosters   ant.Table[Roster]
}

func openDeadlines(t *testing.T, target testdb.Target) *DeadlineDB {
	t.Helper()

	db, err := ant.Open[DeadlineDB](t.Context(), target.Dialect, target.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, db.EnsureCreated(t.Context()))

	return db
}

func newDeadline(id int64, at time.Time) *Deadline {
	return &Deadline{
		ID:    id,
		UTC:   UTCDay{at},
		Maybe: &UTCDay{at},
		Clock: HeldClock{at},
		Shown: ShownDay{at},
		Opt:   OptionalDay{sql.NullTime{Time: at, Valid: true}},
	}
}

// SaveChanges stores the day Update does, also for a type that converts itself (#917).
func TestTrackedDayOfAConverter(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db := openDeadlines(t, target)
		west := time.FixedZone("UTC-5", -5*60*60)
		second := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

		for name, at := range map[string]time.Time{
			"the day it shows":  second.In(west),
			"the day it is UTC": time.Date(2026, 1, 2, 23, 0, 0, 0, west),
		} {
			for _, load := range []string{"one by one", "at once"} {
				t.Run(name+"/"+load, func(t *testing.T) {
					_, err := db.Deadlines.Where(ant.Gt(&Deadlines.ID, 0)).Delete(ctx)
					require.NoError(t, err)

					stored := make([]*Deadline, track.PostponeMin)
					for i := range stored {
						stored[i] = newDeadline(int64(i+1), second)
					}

					_, err = db.Deadlines.InsertMany(ctx, stored)
					require.NoError(t, err)

					for field, set := range map[string]func(to, from *Deadline){
						"utc":   func(to, from *Deadline) { to.UTC = from.UTC },
						"maybe": func(to, from *Deadline) { to.Maybe = from.Maybe },
						"clock": func(to, from *Deadline) { to.Clock = from.Clock },
						"shown": func(to, from *Deadline) { to.Shown = from.Shown },
						"opt":   func(to, from *Deadline) { to.Opt = from.Opt },
					} {
						session := ant.Session(db)

						var saved *Deadline

						if load == "at once" {
							all, err := session.Deadlines.OrderBy(&Deadlines.ID).All(ctx)
							require.NoError(t, err)

							saved = all[0]
						} else {
							saved, err = session.Deadlines.Find(ctx, int64(1))
							require.NoError(t, err)
						}

						set(saved, newDeadline(1, at))
						require.NoError(t, session.SaveChanges(ctx))

						updated, err := db.Deadlines.Find(ctx, int64(2))
						require.NoError(t, err)
						set(updated, newDeadline(2, at))
						require.NoError(t, db.Deadlines.Update(ctx, updated))

						var same bool

						require.NoError(t, target.DB.QueryRowContext(
							ctx,
							"SELECT CASE WHEN a."+field+" = b."+field+" THEN 1 ELSE 0 END"+
								" FROM deadlines a, deadlines b WHERE a.id = 1 AND b.id = 2",
						).Scan(&same))

						require.True(t, same, field)
					}
				})
			}
		}
	})
}

// A key that stores another day is another key, whichever day it shows (#917).
func TestTrackedDayOfAConverterAsAKey(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db := openDeadlines(t, target)
		second := UTCDay{time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
		third := UTCDay{time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)}

		require.NoError(t, db.Rosters.Insert(ctx, &Roster{Day: second, Name: "second"}))
		require.NoError(t, db.Rosters.Insert(ctx, &Roster{Day: third, Name: "third"}))

		session := ant.Session(db)
		roster, err := session.Rosters.Find(ctx, second)
		require.NoError(t, err)

		roster.Day = UTCDay{time.Date(2026, 1, 2, 23, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60))}
		roster.Name = "changed"
		require.ErrorIs(t, session.Rosters.Update(ctx, roster), ant.ErrKeyChanged)

		kept, err := db.Rosters.Find(ctx, third)
		require.NoError(t, err)
		require.Equal(t, "third", kept.Name)
	})
}

// A day that is a key finds its row, whichever call the key goes through.
func TestLocalDayAsAKey(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := context.Background()
		db := openTrips(t, target, ant.WithTracking(true))
		day := time.Date(2026, 1, 2, 0, 0, 0, 0, east)

		holiday := &Holiday{Day: day, Name: "first"}
		require.NoError(t, ant.Add(ctx, db, holiday))
		require.NoError(t, db.SaveChanges(ctx))

		holiday.Name = "second"

		require.NoError(t, db.SaveChanges(ctx), "an update by the key as it was given")

		visit := &Visit{HolidayDay: day}
		require.NoError(t, db.Visits.Insert(ctx, visit))

		requireDay(t, target, "SELECT day FROM holidays")
		requireDay(t, target, "SELECT holiday_day FROM visits")

		fresh := openTrips(t, target)

		found, err := fresh.Holidays.Find(ctx, day)
		require.NoError(t, err)
		require.Equal(t, "second", found.Name)

		found, err = fresh.Holidays.Find(ctx, day) // from the cache of plans
		require.NoError(t, err)
		require.Equal(t, "second", found.Name)

		found, err = fresh.Holidays.FindKey(ctx, day)
		require.NoError(t, err)
		require.Equal(t, "second", found.Name)

		n, err := ant.Related(fresh, found, &Holidays.Visits).Count(ctx)
		require.NoError(t, err)
		require.EqualValues(t, 1, n)

		sum, err := fresh.Holidays.
			Where(ant.MaxRelated(&Holidays.Visits, &Visits.HolidayDay).
				Eq(sql.Null[time.Time]{V: day, Valid: true})).
			Count(ctx)
		require.NoError(t, err)
		require.EqualValues(t, 1, sum)

		third := &Holiday{Day: day, Name: "third"}
		changed, err := fresh.Holidays.UpdateMany(ctx, []*Holiday{third}, ant.F(&Holidays.Name))
		require.NoError(t, err)
		require.EqualValues(t, 1, changed)

		third.Name = ""
		require.NoError(t, fresh.Holidays.Reload(ctx, third))
		require.Equal(t, "third", third.Name)

		require.NoError(t, fresh.Visits.DeleteByID(ctx, visit.ID))
		require.NoError(t, fresh.Holidays.DeleteByID(ctx, day))

		left, err := fresh.Holidays.Count(ctx)
		require.NoError(t, err)
		require.Zero(t, left)
	})
}

// OnDay is a mixin that shows only the rows of one day, given as a local time.
type OnDay struct {
	Day time.Time
}

// ConfigureMixin implements ant.MixinConfigurer.
func (OnDay) ConfigureMixin(m *ant.Mixin) {
	m.Filter("day", func(context.Context) ant.Cond {
		return m.Eq("day", time.Date(2026, 1, 2, 0, 0, 0, 0, east))
	})
}

// Rota embeds it.
type Rota struct {
	ID int64
	OnDay
}

func (Rota) Configure(b *ant.ModelBuilder[Rota]) {
	b.Column(&Rotas.Day).Type("date")
}

var Rotas = ant.Fields[Rota]()

type RotaDB struct {
	ant.Context
	Rotas ant.Table[Rota]
}

// The filter of a mixin names its column by text, and compares a date as a day too.
func TestLocalDayInAMixin(t *testing.T) {
	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		db, err := ant.Open[RotaDB](t.Context(), target.Dialect, target.DSN)
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		require.NoError(t, db.EnsureCreated(t.Context()))

		// In UTC, so that a write that moved the day could not hide a filter that did.
		day := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
		_, err = db.Rotas.InsertMany(t.Context(), []*Rota{
			{OnDay: OnDay{Day: day}},
			{OnDay: OnDay{Day: day.AddDate(0, 0, 1)}},
		})
		require.NoError(t, err)

		n, err := db.Rotas.Count(t.Context())
		require.NoError(t, err)
		require.EqualValues(t, 1, n)
	})
}

// What a function gives from a date column is a day as well: an aggregate, one
// with a FILTER, and a window over the rows beside it.
func TestLocalDayFromAFunction(t *testing.T) {
	type result struct {
		Rows  int64
		Match sql.Null[int64]
	}

	results := ant.Fields[result]()

	testdb.ForEach(t, func(t *testing.T, target testdb.Target) {
		ctx := t.Context()
		db := openTrips(t, target)

		first := time.Date(2026, 1, 2, 0, 0, 0, 0, east)
		second := first.AddDate(0, 0, 1)

		// In UTC, so that a write that moved the days could not hide a condition that
		// did.
		day := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
		rows := []*Trip{newTrip(1, day), newTrip(2, day)}
		rows[1].Day = day.AddDate(0, 0, 1)
		_, err := db.Trips.InsertMany(ctx, rows)
		require.NoError(t, err)

		all := ant.Gt(&Trips.ID, 0)

		null := func(day time.Time) sql.Null[time.Time] {
			return sql.Null[time.Time]{V: day, Valid: true}
		}

		for name, cond := range map[string]ant.Cond{
			"Min":      ant.Min(&Trips.Day).Eq(first),
			"Max":      ant.Max(&Trips.Day).Eq(second),
			"Filter":   ant.Max(&Trips.Day).Filter(all).Eq(second),
			"Nullable": ant.Nullable(ant.Max(&Trips.Day)).Eq(null(second)),
		} {
			got, err := ant.Project[result](
				db.Trips.GroupBy(&Trips.Maybe).Having(cond),
				ant.IntoExpr(&results.Rows, ant.Count()),
			).All(ctx)
			require.NoError(t, err, name)
			require.Equal(t, []result{{Rows: 2}}, got, name)
		}

		// The row whose window gives the day answers with its ID, the other with NULL.
		byID := ant.OrderedBy(ant.Col(&Trips.ID).Asc())

		for name, tt := range map[string]struct {
			cond ant.Cond
			want int64
		}{
			"Lag":  {ant.Lag(&Trips.Day).Over(byID).Eq(null(first)), 2},
			"Lead": {ant.Lead(&Trips.Day).Over(byID).Eq(null(second)), 1},
			"Max":  {ant.Max(&Trips.Day).Over(byID).Eq(first), 1},
		} {
			got, err := ant.Project[result](
				db.Trips.OrderBy(&Trips.ID),
				ant.IntoExpr(
					&results.Match,
					ant.Case[int64]().WhenExpr(tt.cond, ant.Col(&Trips.ID)).End(),
				),
			).All(ctx)
			require.NoError(t, err, name)

			matched := make([]int64, 0, len(got))

			for _, row := range got {
				if row.Match.Valid {
					matched = append(matched, row.Match.V)
				}
			}

			require.Equal(t, []int64{tt.want}, matched, name)
		}
	})
}
