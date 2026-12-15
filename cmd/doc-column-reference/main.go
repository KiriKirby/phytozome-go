package main

import (
	"encoding/json"
	"os"

	"github.com/KiriKirby/phytozome-go/internal/model"
	"github.com/KiriKirby/phytozome-go/internal/prompt"
)

type columnReference struct {
	ID     string `json:"id"`
	Header string `json:"header"`
	Help   string `json:"help"`
}

type rankingReference struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	StatusCodes string `json:"status_codes,omitempty"`
	StatusHelp  string `json:"status_help,omitempty"`
}

type referenceDocument struct {
	Columns       []columnReference  `json:"columns"`
	FamilyRanking []rankingReference `json:"family_ranking"`
}

func main() {
	ids := prompt.KnownColumnHelpIDs()
	columns := make([]columnReference, 0, len(ids))
	for _, id := range ids {
		columns = append(columns, columnReference{
			ID:     id,
			Header: prompt.ColumnDetailLabel(id, prompt.ColumnDisplayOptions{}),
			Help:   prompt.ColumnHelpEnglish(id),
		})
	}
	ranking := make([]rankingReference, 0)
	for _, column := range model.FamilyRankingColumns() {
		ranking = append(ranking, rankingReference{Code: column.Code, Name: column.Name, Kind: column.Kind, StatusCodes: column.StatusCodes, StatusHelp: column.StatusHelp})
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(referenceDocument{Columns: columns, FamilyRanking: ranking}); err != nil {
		panic(err)
	}
}
