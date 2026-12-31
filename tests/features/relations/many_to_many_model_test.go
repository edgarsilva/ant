package relations

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/internal/testdb"
	"github.com/skudra-go/ant/schema"
	"github.com/skudra-go/ant/tests/features/fixture"
)

// A join table holding data of its own is a model, as the many-to-many page
// says ("Keep data on the join table"), and it is registered like any other
// table. It gets the timestamps its embedded Base asks for, and they are NOT
// NULL, so Link has to fill what an insert of the model fills. The pair also
// gets a unique key, so repeating a Link stays harmless.
type Grade struct {
	ant.Base
	StudentID int64
	CourseID  int64
	Mark      int
}

type GradeStudent struct {
	ID     int64
	Name   string
	Grades []GradeCourse
}

func (GradeStudent) Configure(b *ant.ModelBuilder[GradeStudent]) {
	b.ManyToMany(&GradeStudents.Grades).
		Through("grades").
		PivotColumns("student_id", "course_id")
}

type GradeCourse struct {
	ID    int64
	Title string
}

type GradeDB struct {
	ant.Context
	GradeStudents ant.Table[GradeStudent]
	GradeCourses  ant.Table[GradeCourse]
	Grades        ant.Table[Grade]
}

var (
	GradeStudents = ant.Fields[GradeStudent]()
	GradeCourses  = ant.Fields[GradeCourse]()
)

func TestManyToManyThroughAModel(t *testing.T) {
	fixture.Each(t, func(t *testing.T, target testdb.Target) {
		db := fixture.Open[GradeDB](t, target)
		ctx := t.Context()
		require.NoError(t, db.EnsureCreated(ctx))

		ann := &GradeStudent{Name: "Ann"}
		math := &GradeCourse{Title: "Math"}

		require.NoError(t, db.GradeStudents.Insert(ctx, ann))
		require.NoError(t, db.GradeCourses.Insert(ctx, math))

		count := func(t *testing.T) int {
			t.Helper()

			rows, err := ant.Raw[int](
				db,
				`SELECT count(*) FROM grades WHERE student_id = ? AND course_id = ?`,
				ann.ID,
				math.ID,
			).First(ctx)
			require.NoError(t, err)

			return *rows
		}

		t.Run("Link writes the pair and the columns the model needs", func(t *testing.T) {
			require.NoError(t, ant.Link(ctx, db, ann, &GradeStudents.Grades, math))
			require.Equal(t, 1, count(t))
		})

		t.Run("repeating a Link is harmless", func(t *testing.T) {
			for range 3 {
				require.NoError(t, ant.Link(ctx, db, ann, &GradeStudents.Grades, math))
			}

			require.Equal(t, 1, count(t))
		})
	})
}

// The foreign keys of a join table take options where the table is a model: each
// has a relation of its own, which says what the option applies to (#856).
type LabelledDocument struct {
	ID     int64
	Labels []DocumentLabel
}

func (LabelledDocument) Configure(b *ant.ModelBuilder[LabelledDocument]) {
	b.ManyToMany(&LabelledDocuments.Labels).
		Through("document_labelings").
		PivotColumns("document_id", "label_id")
}

type DocumentLabel struct {
	ID   int64
	Name string
}

type DocumentLabeling struct {
	DocumentID int64
	Document   *LabelledDocument
	LabelID    int64
	Label      *DocumentLabel
}

func (DocumentLabeling) Configure(b *ant.ModelBuilder[DocumentLabeling]) {
	b.CompositeKey(ant.F(&DocumentLabelings.DocumentID), ant.F(&DocumentLabelings.LabelID))
	b.BelongsTo(&DocumentLabelings.Document).OnDelete(ant.Cascade)

	b.BelongsTo(&DocumentLabelings.Label).
		OnDelete(ant.Restrict).
		ConstraintName("fk_document_labels_label").
		NoIndex()
}

type LabelDB struct {
	ant.Context
	Documents ant.Table[LabelledDocument]
	Labels    ant.Table[DocumentLabel]
	Labelings ant.Table[DocumentLabeling]
}

var (
	LabelledDocuments = ant.Fields[LabelledDocument]()
	DocumentLabels    = ant.Fields[DocumentLabel]()
	DocumentLabelings = ant.Fields[DocumentLabeling]()
)

func TestManyToManyForeignKeyOptions(t *testing.T) {
	fixture.Each(t, func(t *testing.T, target testdb.Target) {
		built, err := ant.SchemaOf[LabelDB](target.Dialect)
		require.NoError(t, err)

		table := built.Table(schema.Ref{Name: "document_labelings"})
		require.NotNil(t, table)
		require.Empty(t, table.Indexes, "NoIndex leaves out the one on label_id")

		names := make([]string, 0, len(table.ForeignKeys))

		for _, key := range table.ForeignKeys {
			names = append(names, key.Name)
		}

		require.ElementsMatch(
			t,
			[]string{"document_labelings_document_id_fkey", "fk_document_labels_label"},
			names,
		)

		db := fixture.Open[LabelDB](t, target)
		ctx := t.Context()
		require.NoError(t, db.EnsureCreated(ctx))

		document, label := &LabelledDocument{}, &DocumentLabel{Name: "urgent"}
		require.NoError(t, db.Documents.Insert(ctx, document))
		require.NoError(t, db.Labels.Insert(ctx, label))
		require.NoError(t, ant.Link(ctx, db, document, &LabelledDocuments.Labels, label))

		_, err = db.Labels.Where(ant.Eq(&DocumentLabels.ID, label.ID)).Delete(ctx)
		require.Error(t, err)

		labels, err := db.Labels.Count(ctx)
		require.NoError(t, err)
		require.EqualValues(t, 1, labels, "a label in use stays")

		_, err = db.Documents.Where(ant.Eq(&LabelledDocuments.ID, document.ID)).Delete(ctx)
		require.NoError(t, err)

		links, err := db.Labelings.Count(ctx)
		require.NoError(t, err)
		require.Zero(t, links, "a document takes its links with it")

		_, err = db.Labels.Where(ant.Eq(&DocumentLabels.ID, label.ID)).Delete(ctx)
		require.NoError(t, err, "and then the label can go")
	})
}
