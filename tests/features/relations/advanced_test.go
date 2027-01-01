package relations

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/tests/features/fixture"
)

// Country has posts through its users, with no key of its own on Article.
type Country struct {
	ID       int64
	Name     string
	Members  []Member
	Articles []Article
	Top      *Article
}

func (Country) Configure(b *ant.ModelBuilder[Country]) {
	b.HasManyThrough(&Countries.Articles, &Members.CountryID, &Articles.MemberID)
	b.HasOneThrough(&Countries.Top, &Members.CountryID, &Articles.MemberID)
}

// Member belongs to a country.
type Member struct {
	ID        int64
	CountryID int64
	Name      string
	Articles  []Article
}

// Article belongs to a member.
type Article struct {
	ID       int64
	MemberID int64
	Title    string
}

// ThroughDB holds them.
type ThroughDB struct {
	ant.Context
	Countries ant.Table[Country]
	Members   ant.Table[Member]
	Articles  ant.Table[Article]
}

// Probes.
var (
	Countries = ant.Fields[Country]()
	Members   = ant.Fields[Member]()
	Articles  = ant.Fields[Article]()
)

const throughDDL = `
	CREATE TABLE countries (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL);
	CREATE TABLE members (id BIGSERIAL PRIMARY KEY, country_id BIGINT NOT NULL, name TEXT NOT NULL);
	CREATE TABLE articles (id BIGSERIAL PRIMARY KEY, member_id BIGINT NOT NULL, title TEXT NOT NULL)`

// A through relation crosses a table in between. It reads like any relation, and
// is never written, since the rows belong to the models in the middle.
func TestThrough(t *testing.T) {
	fixture.RunTrackedWith(t, throughDDL, func(t *testing.T, db *ThroughDB) {
		ctx := t.Context()

		latvia := &Country{
			Name: "Latvia",
			Members: []Member{
				{Name: "A", Articles: []Article{{Title: "one"}, {Title: "two"}}},
				{Name: "B", Articles: []Article{{Title: "three"}}},
			},
		}

		empty := &Country{Name: "Nowhere"}
		require.NoError(t, db.Countries.Insert(ctx, latvia, empty))
		require.NoError(t, db.ClearTracked(ctx))

		t.Run("Include loads across the middle table", func(t *testing.T) {
			countries, err := db.Countries.OrderBy(&Countries.Name).
				Include(&Countries.Articles, func(q *ant.Query[Article]) *ant.Query[Article] {
					return q.OrderBy(&Articles.Title)
				}).
				NoTracking().
				All(ctx)
			require.NoError(t, err)

			titles := []string{}

			for _, a := range countries[0].Articles {
				titles = append(titles, a.Title)
			}

			require.Equal(t, []string{"one", "three", "two"}, titles)
			require.Empty(t, countries[1].Articles)
			require.NotNil(t, countries[1].Articles, "loaded, and empty")
		})

		t.Run("Has and counts work", func(t *testing.T) {
			countries, err := db.Countries.Where(ant.Has(&Countries.Articles, ant.Eq(&Articles.Title, "three"))).
				NoTracking().
				All(ctx)
			require.NoError(t, err)
			require.Len(t, countries, 1)
			require.Equal(t, "Latvia", countries[0].Name)
		})

		t.Run("IncludeOne reads one row", func(t *testing.T) {
			country, err := db.Countries.IncludeOne(&Countries.Top).
				Where(ant.Eq(&Countries.Name, "Latvia")).
				NoTracking().
				First(ctx)
			require.NoError(t, err)
			require.NotNil(t, country.Top)
		})

		t.Run("saving does not touch the relation", func(t *testing.T) {
			country, err := db.Countries.Include(&Countries.Articles).
				Where(ant.Eq(&Countries.Name, "Latvia")).
				First(ctx)
			require.NoError(t, err)

			country.Articles = nil

			require.NoError(t, db.SaveChanges(ctx))
			count, err := db.Articles.Count(ctx)
			require.NoError(t, err)
			require.EqualValues(t, 3, count)
		})
	})
}

// Remark attaches to a post or a video. OwnerType says which, and the same field
// holds the key for both.
type Remark struct {
	ID        int64
	OwnerID   int64
	OwnerType string
	Text      string
	Post      *Essay
	Video     *Video
}

func (Remark) Configure(b *ant.ModelBuilder[Remark]) {
	b.BelongsTo(&Remarks.Post).ForeignKey(&Remarks.OwnerID).Morph(&Remarks.OwnerType, "post")
	b.BelongsTo(&Remarks.Video).ForeignKey(&Remarks.OwnerID).Morph(&Remarks.OwnerType, "video")
}

// Essay has comments, recognised by their OwnerType.
type Essay struct {
	ID      int64
	Title   string
	Remarks []Remark
}

func (Essay) Configure(b *ant.ModelBuilder[Essay]) {
	b.HasMany(&Essays.Remarks).ForeignKey(&Remarks.OwnerID).Morph(&Remarks.OwnerType, "post")
}

// Video has comments too, with the same keys as some blog.
type Video struct {
	ID      int64
	Name    string
	Remarks []Remark
}

func (Video) Configure(b *ant.ModelBuilder[Video]) {
	b.HasMany(&Videos.Remarks).ForeignKey(&Remarks.OwnerID).Morph(&Remarks.OwnerType, "video")
}

// MorphDB holds them.
type MorphDB struct {
	ant.Context
	Essays  ant.Table[Essay]
	Videos  ant.Table[Video]
	Remarks ant.Table[Remark]
}

// Probes.
var (
	Remarks = ant.Fields[Remark]()
	Essays  = ant.Fields[Essay]()
	Videos  = ant.Fields[Video]()
)

const morphDDL = `
	CREATE TABLE essays (id BIGSERIAL PRIMARY KEY, title TEXT NOT NULL);
	CREATE TABLE videos (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL);
	CREATE TABLE remarks (id BIGSERIAL PRIMARY KEY, owner_id BIGINT NOT NULL, owner_type TEXT NOT NULL, text TEXT NOT NULL)`

// A polymorphic relation keeps one foreign key for several tables. Essay 1 and
// Video 1 share a key, and each sees only its own comments.
func TestPolymorphicRelations(t *testing.T) {
	fixture.RunTrackedWith(t, morphDDL, func(t *testing.T, db *MorphDB) {
		ctx := t.Context()
		blog := &Essay{Title: "b", Remarks: []Remark{{Text: "on the blog"}}}
		video := &Video{Name: "v", Remarks: []Remark{{Text: "on the video"}, {Text: "also"}}}

		require.NoError(t, db.Essays.Insert(ctx, blog))
		require.NoError(t, db.Videos.Insert(ctx, video))
		require.Equal(t, blog.ID, video.ID, "the point of the test")
		require.NoError(t, db.ClearTracked(ctx))

		t.Run("saving through the relation sets the type", func(t *testing.T) {
			count, err := db.Remarks.Where(ant.Eq(&Remarks.OwnerType, "video")).Count(ctx)
			require.NoError(t, err)
			require.EqualValues(t, 2, count)
		})

		t.Run("Include sees only its own type", func(t *testing.T) {
			loaded, err := db.Essays.Include(&Essays.Remarks).NoTracking().First(ctx)
			require.NoError(t, err)
			require.Len(t, loaded.Remarks, 1)
			require.Equal(t, "on the blog", loaded.Remarks[0].Text)
		})

		t.Run("the other direction loads the right parent", func(t *testing.T) {
			comments, err := db.Remarks.IncludeOne(&Remarks.Post).
				IncludeOne(&Remarks.Video).
				OrderBy(&Remarks.ID).
				NoTracking().
				All(ctx)
			require.NoError(t, err)
			require.NotNil(t, comments[0].Post)
			require.Nil(t, comments[0].Video)
			require.Nil(t, comments[1].Post)
			require.NotNil(t, comments[1].Video)
		})

		t.Run("the type column is read even when Column leaves it out", func(t *testing.T) {
			comments, err := db.Remarks.Column(&Remarks.Text).
				IncludeOne(&Remarks.Post).
				IncludeOne(&Remarks.Video).
				OrderBy(&Remarks.ID).
				NoTracking().
				All(ctx)
			require.NoError(t, err)
			require.NotNil(t, comments[0].Post)
			require.Nil(t, comments[0].Video)
			require.Nil(t, comments[1].Post)
			require.NotNil(t, comments[1].Video)
		})

		t.Run("Has and joins are scoped", func(t *testing.T) {
			blogs, err := db.Essays.Where(ant.Has(&Essays.Remarks, ant.Eq(&Remarks.Text, "on the video"))).
				NoTracking().
				All(ctx)
			require.NoError(t, err)
			require.Empty(t, blogs)

			pairs, err := db.Essays.JoinMany(&Essays.Remarks).
				Select(func(b *Essay, c *Remark) string { return c.Text }).
				All(ctx)
			require.NoError(t, err)
			require.Equal(t, []string{"on the blog"}, pairs)
		})
	})
}

var fictionGenre = "fiction"

// Novelist shows scoped relations, latest-of-many, and inverse relations.
type Novelist struct {
	ID       int64
	Name     string
	Novels   []Novel
	Live     []Novel
	Fiction  []Novel
	Newest   *Novel
	Earliest *Novel
}

func (Novelist) Configure(b *ant.ModelBuilder[Novelist]) {
	b.HasMany(&Novelists.Novels).ForeignKey(&Novels.NovelistID).Inverse(&Novels.Novelist)
	b.HasMany(&Novelists.Live).ForeignKey(&Novels.NovelistID).Where(ant.Eq(&Novels.Published, true))

	b.HasMany(&Novelists.Fiction).
		ForeignKey(&Novels.NovelistID).
		Where(ant.Eq(&Novels.Genre, &fictionGenre))

	b.HasOne(&Novelists.Newest).ForeignKey(&Novels.NovelistID).Latest(&Novels.Year)
	b.HasOne(&Novelists.Earliest).ForeignKey(&Novels.NovelistID).Oldest(&Novels.Year)
}

// Novel belongs to an author, and touches it when written.
type Novel struct {
	ID         int64
	NovelistID int64
	Title      string
	Year       int
	Published  bool
	Genre      *string
	Novelist   *Novelist
}

// LibraryDB holds them.
type LibraryDB struct {
	ant.Context
	Novelists ant.Table[Novelist]
	Novels    ant.Table[Novel]
}

// Probes.
var (
	Novelists = ant.Fields[Novelist]()
	Novels    = ant.Fields[Novel]()
)

const libraryDDL = `
	CREATE TABLE novelists (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL);
	CREATE TABLE novels (id BIGSERIAL PRIMARY KEY, novelist_id BIGINT NOT NULL, title TEXT NOT NULL, year INT NOT NULL, published BOOLEAN NOT NULL, genre TEXT)`

func TestScopedAndChosenRelations(t *testing.T) {
	fixture.RunWith(t, libraryDDL, func(t *testing.T, db *LibraryDB) {
		ctx := t.Context()
		author := &Novelist{Name: "A"}
		other := &Novelist{Name: "B"}
		require.NoError(t, db.Novelists.Insert(ctx, author, other))

		require.NoError(t, db.Novels.Insert(ctx,
			&Novel{
				NovelistID: author.ID,
				Title:      "first",
				Year:       1990,
				Published:  true,
			},
			&Novel{NovelistID: author.ID, Title: "second", Year: 2000},
			&Novel{
				NovelistID: author.ID,
				Title:      "third",
				Year:       2010,
				Published:  true,
			},
			&Novel{NovelistID: other.ID, Title: "only", Year: 2005}))

		t.Run("a scoped relation sees what its condition allows", func(t *testing.T) {
			loaded, err := db.Novelists.Include(&Novelists.Live).Find(ctx, author.ID)
			require.NoError(t, err)
			require.Len(t, loaded.Live, 2)
		})

		t.Run("counts and Has follow the scope", func(t *testing.T) {
			authors, err := db.Novelists.Where(ant.Has(&Novelists.Live)).All(ctx)
			require.NoError(t, err)
			require.Len(t, authors, 1)
			require.Equal(t, "A", authors[0].Name)
		})

		t.Run("Latest and Oldest choose one row per parent", func(t *testing.T) {
			authors, err := db.Novelists.IncludeOne(&Novelists.Newest).
				IncludeOne(&Novelists.Earliest).
				OrderBy(&Novelists.Name).
				All(ctx)
			require.NoError(t, err)
			require.Equal(t, "third", authors[0].Newest.Title)
			require.Equal(t, "first", authors[0].Earliest.Title)
			require.Equal(t, "only", authors[1].Newest.Title)
		})

		t.Run("Inverse fills the pointer back with no query", func(t *testing.T) {
			loaded, err := db.Novelists.Include(&Novelists.Novels).Find(ctx, author.ID)
			require.NoError(t, err)
			require.Same(t, loaded, loaded.Novels[0].Novelist)
		})
	})
}

func TestScopedRelationSetsEqValuesOnSave(t *testing.T) {
	fixture.RunTrackedWith(t, libraryDDL, func(t *testing.T, db *LibraryDB) {
		ctx := t.Context()
		author := &Novelist{Name: "A"}
		require.NoError(t, db.Novelists.Insert(ctx, author))
		draft := &Novel{NovelistID: author.ID, Title: "second"}
		require.NoError(t, db.Novels.Insert(ctx,
			&Novel{NovelistID: author.ID, Title: "first", Published: true},
			draft,
			&Novel{NovelistID: author.ID, Title: "third", Published: true}))

		require.NoError(t, db.ClearTracked(ctx))

		loaded, err := db.Novelists.Include(&Novelists.Live).Find(ctx, author.ID)
		require.NoError(t, err)
		require.Len(t, loaded.Live, 2)

		loaded.Live = append(loaded.Live, Novel{Title: "new-live"})

		require.NoError(t, db.SaveChanges(ctx))
		require.NoError(t, db.ClearTracked(ctx))

		reloaded, err := db.Novelists.Include(&Novelists.Live).Find(ctx, author.ID)
		require.NoError(t, err)
		require.Len(t, reloaded.Live, 3)

		stored, err := db.Novels.Where(ant.Eq(&Novels.Title, "new-live")).Single(ctx)
		require.NoError(t, err)
		require.True(t, stored.Published)

		reloaded.Live = append(reloaded.Live, Novel{ID: draft.ID})

		require.NoError(t, db.SaveChanges(ctx))
		require.NoError(t, db.ClearTracked(ctx))

		reloaded, err = db.Novelists.Include(&Novelists.Live).Find(ctx, author.ID)
		require.NoError(t, err)
		require.Len(t, reloaded.Live, 4)

		stored, err = db.Novels.Find(ctx, draft.ID)
		require.NoError(t, err)
		require.True(t, stored.Published)
		require.Equal(t, "second", stored.Title, "a scoped save writes only the relation's fields")

		editedTitle := reloaded.Live[0].Title
		reloaded.Live[0].Published = false

		require.NoError(t, db.SaveChanges(ctx))
		require.NoError(t, db.ClearTracked(ctx))

		stored, err = db.Novels.Where(ant.Eq(&Novels.Title, editedTitle)).Single(ctx)
		require.NoError(t, err)

		require.False(
			t,
			stored.Published,
			"an unmoved relation does not overwrite an explicit edit",
		)
	})
}

func TestScopedRelationCopiesPointerEqValues(t *testing.T) {
	fixture.RunTrackedWith(t, libraryDDL, func(t *testing.T, db *LibraryDB) {
		ctx := t.Context()
		author := &Novelist{Name: "A"}
		require.NoError(t, db.Novelists.Insert(ctx, author))
		require.NoError(t, db.ClearTracked(ctx))

		loaded, err := db.Novelists.Include(&Novelists.Fiction).Find(ctx, author.ID)
		require.NoError(t, err)
		require.Empty(t, loaded.Fiction)

		loaded.Fiction = append(loaded.Fiction, Novel{Title: "one"}, Novel{Title: "two"})

		require.NoError(t, db.SaveChanges(ctx))

		first := loaded.Fiction[0].Genre
		second := loaded.Fiction[1].Genre

		require.NotNil(t, first)
		require.NotNil(t, second)
		require.Equal(t, fictionGenre, *first)
		require.Equal(t, fictionGenre, *second)
		require.NotSame(t, &fictionGenre, first, "a row must not hold the scope's own pointer")
		require.NotSame(t, first, second, "each row needs its own value")

		*first = "mystery"

		require.Equal(
			t,
			"fiction",
			fictionGenre,
			"editing a row must not move the relation's scope",
		)

		require.Equal(t, "fiction", *second, "editing one row must not change another")
	})
}

func TestScopedRelationDetachesEqualPointerEqValues(t *testing.T) {
	fixture.RunTrackedWith(t, libraryDDL, func(t *testing.T, db *LibraryDB) {
		ctx := t.Context()
		author := &Novelist{Name: "A"}
		require.NoError(t, db.Novelists.Insert(ctx, author))
		require.NoError(t, db.ClearTracked(ctx))

		loaded, err := db.Novelists.Include(&Novelists.Fiction).Find(ctx, author.ID)
		require.NoError(t, err)

		shared := fictionGenre
		loaded.Fiction = append(
			loaded.Fiction,
			Novel{Title: "scope", Genre: &fictionGenre},
			Novel{Title: "shared", Genre: &shared},
		)

		require.NoError(t, db.SaveChanges(ctx))

		first := loaded.Fiction[0].Genre
		second := loaded.Fiction[1].Genre

		require.NotSame(t, &fictionGenre, first, "an equal value must still be detached")
		require.NotSame(t, &shared, second, "an existing equal pointer must not survive")
		require.NotSame(t, first, second)

		*first = "mystery"

		require.Equal(t, "fiction", fictionGenre)
		require.Equal(t, "fiction", shared)
		require.Equal(t, "fiction", *second)
	})
}

func TestScopedRelationLeavesKeylessLoadedRowEdits(t *testing.T) {
	fixture.RunTrackedWith(t, libraryDDL, func(t *testing.T, db *LibraryDB) {
		ctx := t.Context()
		author := &Novelist{Name: "A"}
		require.NoError(t, db.Novelists.Insert(ctx, author))
		novel := &Novel{NovelistID: author.ID, Title: "original", Published: true}
		require.NoError(t, db.Novels.Insert(ctx, novel))
		require.NoError(t, db.ClearTracked(ctx))

		loaded, err := db.Novelists.Include(&Novelists.Live).Find(ctx, author.ID)
		require.NoError(t, err)
		require.Len(t, loaded.Live, 1)

		replacement := Novel{ID: loaded.Live[0].ID, Title: "replacement"}
		loaded.Live[0] = replacement

		require.NoError(t, db.SaveChanges(ctx))
		require.NoError(t, db.ClearTracked(ctx))

		stored, err := db.Novels.Find(ctx, replacement.ID)
		require.NoError(t, err)
		require.Equal(t, author.ID, stored.NovelistID, "the relation repairs the missing key")
		require.Equal(t, "replacement", stored.Title)
		require.False(t, stored.Published, "an unmoved row keeps its explicit scoped edit")
	})
}

// Discussion's UpdatedAt moves when a reply is written, with Touch.
type Discussion struct {
	ID        int64
	UpdatedAt time.Time
	Answers   []Answer
}

// Answer touches its thread.
type Answer struct {
	ID           int64
	DiscussionID int64
	Text         string
	Discussion   *Discussion
}

func (Answer) Configure(b *ant.ModelBuilder[Answer]) { b.BelongsTo(&Answers.Discussion).Touch() }

// BoardDB holds them.
type BoardDB struct {
	ant.Context
	Discussions ant.Table[Discussion]
	Answers     ant.Table[Answer]
}

// Answers is Answer's probe.
var Answers = ant.Fields[Answer]()

func TestTouch(t *testing.T) {
	const ddl = `
		CREATE TABLE discussions (id BIGSERIAL PRIMARY KEY, updated_at TIMESTAMPTZ NOT NULL);
		CREATE TABLE answers (id BIGSERIAL PRIMARY KEY, discussion_id BIGINT NOT NULL, text TEXT NOT NULL)`
	fixture.RunTrackedWith(t, ddl, func(t *testing.T, db *BoardDB) {
		ctx := t.Context()
		thread := &Discussion{}
		require.NoError(t, db.Discussions.Insert(ctx, thread))
		_, err := ant.Raw[any](db, "UPDATE discussions SET updated_at = '2000-01-01'").Exec(ctx)
		require.NoError(t, err)

		reply := &Answer{DiscussionID: thread.ID, Text: "hi"}
		require.NoError(t, db.Answers.Insert(ctx, reply))

		stored, err := ant.Raw[time.Time](db, "SELECT updated_at FROM discussions").First(ctx)
		require.NoError(t, err)
		require.Greater(t, stored.Year(), 2000)
	})
}

// Rejoinder can leave its debate, and touches it.
type Rejoinder struct {
	ID       int64
	DebateID *int64
	Text     string
	Debate   *Debate
}

func (Rejoinder) Configure(b *ant.ModelBuilder[Rejoinder]) {
	b.BelongsTo(&Rejoinders.Debate).Touch()
}

// Debate's UpdatedAt moves when a rejoinder is written, or leaves it.
type Debate struct {
	ID         int64
	UpdatedAt  time.Time
	Rejoinders []Rejoinder
}

// DebateDB holds them.
type DebateDB struct {
	ant.Context
	Debates    ant.Table[Debate]
	Rejoinders ant.Table[Rejoinder]
}

// The probes of the debates and their rejoinders.
var (
	Debates    = ant.Fields[Debate]()
	Rejoinders = ant.Fields[Rejoinder]()
)

// A child that leaves its parent touches it, and the one it moves to (#841).
func TestTouchReachesTheParentAChildLeaves(t *testing.T) {
	const ddl = `
		CREATE TABLE debates (id BIGSERIAL PRIMARY KEY, updated_at TIMESTAMPTZ NOT NULL);
		CREATE TABLE rejoinders (id BIGSERIAL PRIMARY KEY, debate_id BIGINT REFERENCES debates, text TEXT NOT NULL)`

	for name, c := range map[string]struct {
		change  func(t *testing.T, db *DebateDB, from, to *Debate)
		touched []bool
	}{
		"unlinked by a slice": {
			func(_ *testing.T, _ *DebateDB, from, _ *Debate) {
				from.Rejoinders = from.Rejoinders[:1]
			},
			[]bool{true, false},
		},
		"moved by its foreign key": {
			func(t *testing.T, db *DebateDB, from, to *Debate) {
				rejoinder, err := db.Rejoinders.Find(t.Context(), from.Rejoinders[1].ID)
				require.NoError(t, err)

				rejoinder.DebateID = &to.ID
			},
			[]bool{true, true},
		},
		"edited": {
			func(_ *testing.T, _ *DebateDB, from, _ *Debate) { from.Rejoinders[1].Text = "new" },
			[]bool{true, false},
		},
		"left alone": {
			func(*testing.T, *DebateDB, *Debate, *Debate) {},
			[]bool{false, false},
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture.RunTrackedWith(t, ddl, func(t *testing.T, db *DebateDB) {
				ctx := t.Context()
				from := &Debate{Rejoinders: []Rejoinder{{Text: "one"}, {Text: "two"}}}
				to := &Debate{}

				require.NoError(t, db.Debates.Insert(ctx, from))
				require.NoError(t, db.Debates.Insert(ctx, to))

				_, err := ant.Raw[any](db, "UPDATE debates SET updated_at = '2000-01-01'").Exec(ctx)
				require.NoError(t, err)

				require.NoError(t, db.ClearTracked(ctx))

				read, err := db.Debates.Include(&Debates.Rejoinders).Find(ctx, from.ID)
				require.NoError(t, err)
				require.Len(t, read.Rejoinders, 2)

				c.change(t, db, read, to)
				require.NoError(t, db.SaveChanges(ctx))

				for i, id := range []int64{from.ID, to.ID} {
					debate, err := db.Debates.NoTracking().Find(ctx, id)
					require.NoError(t, err)
					require.Equal(t, c.touched[i], debate.UpdatedAt.Year() > 2000, "debate %d", i)
				}
			})
		})
	}
}
