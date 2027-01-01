package dialect_test

import (
	"errors"
	"testing"

	"github.com/skudra-go/ant/dialect"
	"github.com/skudra-go/ant/dialect/mysql"
	"github.com/skudra-go/ant/dialect/postgres"
	"github.com/skudra-go/ant/internal/errs"
	"github.com/skudra-go/ant/qb"
)

// MariaDB has no FOR SHARE, only the older LOCK IN SHARE MODE, which takes
// NOWAIT and SKIP LOCKED after it all the same (#379).
func TestSharedLockOfEachDatabase(t *testing.T) {
	stmt := &qb.Select{
		Columns: []qb.Selected{{Value: qb.Column{Name: "a"}}},
		Lock:    &qb.Lock{Mode: "SHARE", NoWait: true},
	}

	for _, c := range []struct {
		d    dialect.Dialect
		want string
	}{
		{postgres.Dialect, `SELECT "a" FOR SHARE NOWAIT`},
		{mysql.Dialect, "SELECT `a` FOR SHARE NOWAIT"},
		{mysql.MariaDB, "SELECT `a` LOCK IN SHARE MODE NOWAIT"},
	} {
		t.Run(c.d.Name(), func(t *testing.T) {
			got, _, err := c.d.Render(stmt)
			if err != nil {
				t.Fatal(err)
			}

			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// Only PostgreSQL carries a lock into a derived table, and no database into a
// CTE, so a lock that would hold nothing is an error. A lock inside a derived
// table is on a table of its own (#855).
func TestLockThatWouldHoldNothing(t *testing.T) {
	columns := []qb.Selected{{Value: qb.Star{}}}
	lock := &qb.Lock{Mode: "UPDATE"}
	table := qb.Source{Table: &qb.TableRef{Name: "users"}}
	plain := &qb.Select{Columns: columns, From: table}
	locked := &qb.Select{Columns: columns, From: table, Lock: lock}
	cte := &qb.Select{Columns: columns, From: qb.Source{Name: "c"}}

	for _, c := range []struct {
		name            string
		stmt            *qb.Select
		postgres, mysql bool
	}{
		{"table", locked, true, true},
		{
			"derived table",
			&qb.Select{
				Columns: columns,
				From:    qb.Source{Sub: plain, Alias: "d"},
				Lock:    lock,
			},
			true,
			false,
		},
		{
			"raw SQL",
			&qb.Select{
				Columns: columns,
				From:    qb.Source{Raw: &qb.Fragment{SQL: "SELECT * FROM users"}, Alias: "d"},
				Lock:    lock,
			},
			true,
			false,
		},
		{
			"values",
			&qb.Select{
				Columns: columns,
				From: qb.Source{
					Values: &qb.Values{Columns: []string{"a"}, Rows: [][]qb.Expr{{qb.Param{Value: 1}}}},
					Alias:  "d",
				},
				Lock: lock,
			},
			false,
			false,
		},
		{
			"derived table over a CTE",
			&qb.Select{
				Columns: columns,
				From:    qb.Source{Sub: cte, Alias: "d"},
				Lock:    lock,
			},
			false,
			false,
		},
		{
			"derived set operation",
			&qb.Select{
				Columns: columns,
				From: qb.Source{
					Sub: &qb.Select{
						Columns: columns,
						From:    table,
						Sets:    []qb.SetOp{{Kind: "UNION", Select: plain}},
					},
					Alias: "d",
				},
				Lock: lock,
			},
			false,
			false,
		},
		{
			"set operation",
			&qb.Select{
				Columns: columns,
				From:    table,
				Sets:    []qb.SetOp{{Kind: "UNION", Select: plain}},
				Lock:    lock,
			},
			false,
			false,
		},
		{
			"lock inside a derived table",
			&qb.Select{
				Columns: columns,
				From:    qb.Source{Sub: locked, Alias: "d"},
			},
			true,
			true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			for d, want := range map[dialect.Dialect]bool{
				postgres.Dialect: c.postgres,
				mysql.Dialect:    c.mysql,
				mysql.MariaDB:    c.mysql,
			} {
				_, _, err := d.Render(c.stmt)
				if (err == nil) != want || err != nil && !errors.Is(err, errs.ErrUnsupported) {
					t.Errorf("%s: got %v, want it rendered: %v", d.Name(), err, want)
				}
			}
		})
	}
}
