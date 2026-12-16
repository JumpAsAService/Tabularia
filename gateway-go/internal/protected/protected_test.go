package protected

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type missing struct{ asked int }

func (m *missing) Query(context.Context, string, ...any) (pgx.Rows, error) {
	m.asked++
	return nil, &pgconn.PgError{Code: "42P01", Message: "relation does not exist"}
}

func (m *missing) QueryRow(context.Context, string, ...any) pgx.Row { return nil }

// A database without the models' tables has no model: nothing is protected, and nothing fails.
func TestADatabaseWithoutTheTablesOfTheModelsHasNoProtectedDatasource(t *testing.T) {
	q := &missing{}
	got, err := Of(context.Background(), q, []int64{1}, []string{"datasets/1/x.parquet"})
	if err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	if why, err := Check(context.Background(), q, nil, []int64{1}, nil); err != nil || why != "" {
		t.Fatalf("%q %v", why, err)
	}
}

func TestWhatNeedsNoCheckAsksNothing(t *testing.T) {
	q := &missing{}
	if _, err := Of(context.Background(), q, nil, nil); err != nil || q.asked != 0 {
		t.Fatalf("%v %d", err, q.asked)
	}
}
