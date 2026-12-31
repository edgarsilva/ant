package model_definition

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/dialect/postgres"
)

// Setlist is right, and Encore configures Setlist's relation as its own.
type Setlist struct {
	ID    int64
	Songs []Song
}

func (Setlist) Configure(b *ant.ModelBuilder[Setlist]) {
	b.ManyToMany(&Setlists.Songs).Through("setlist_songs")
}

type Song struct{ ID int64 }

type Encore struct{ ID int64 }

func (Encore) Configure(b *ant.ModelBuilder[Encore]) {
	b.HasMany(&Setlists.Songs).NoIndex()
}

var Setlists = ant.Fields[Setlist]()

// A model refused for configuring another model's relation leaves that model as it
// was (#856).
func TestRefusedModelLeavesOthersAlone(t *testing.T) {
	_, err := ant.SchemaOf[struct {
		ant.Context
		Encores ant.Table[Encore]
	}](postgres.Dialect)
	require.ErrorIs(t, err, ant.ErrWrongModel)
	require.ErrorContains(t, err, "Setlist.Songs is not a relation of Encore")

	_, err = ant.SchemaOf[struct {
		ant.Context
		Setlists ant.Table[Setlist]
	}](postgres.Dialect)
	require.NoError(t, err)
}
