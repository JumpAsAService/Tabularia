package part

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet/file"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// The file of a batch. What is defended: it holds every row appended, in order, with the
// declared types; a batch many times the rows built at once is written whole; a batch given up,
// or left by a pod that was killed, leaves nothing on disk.

func decoder(t *testing.T) *rows.Decoder {
	t.Helper()
	dec, err := rows.NewDecoder([]rows.Column{{Name: "id", Type: rows.Integer}, {Name: "note", Type: rows.Text}})
	if err != nil {
		t.Fatal(err)
	}
	return dec
}

func message(i int) rows.Message {
	return rows.Message{Partition: int32(i % 3), Offset: int64(i), Timestamp: time.UnixMicro(int64(i)),
		Value: []byte(fmt.Sprintf(`{"id": %d, "note": "row %d"}`, i, i))}
}

func TestABatchFarLargerThanTheRowsBuiltAtOnceIsReadBackWhole(t *testing.T) {
	dir := t.TempDir()
	w, err := Create(dir, decoder(t))
	if err != nil {
		t.Fatal(err)
	}
	const n = 3*chunkRows + 17
	for i := 0; i < n; i++ {
		if err := w.Append(message(i)); err != nil {
			t.Fatal(err)
		}
	}
	// a message that does not fit adds nothing and leaves the file as it was
	if err := w.Append(rows.Message{Value: []byte(`{"id": "x"}`)}); err == nil {
		t.Fatal("a message that does not fit was appended")
	}
	if w.Rows() != n {
		t.Fatalf("rows: %d", w.Rows())
	}
	path, size, err := w.Close()
	if err != nil || size == 0 {
		t.Fatalf("close: %v, %d bytes", err, size)
	}
	rdr, err := file.OpenParquetFile(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rdr.Close()
	if rdr.NumRows() != n {
		t.Fatalf("the file holds %d rows", rdr.NumRows())
	}
	// the statistics the engines prune by
	if st, err := rdr.MetaData().RowGroup(0).ColumnChunk(0); err != nil || !func() bool { ok, _ := st.StatsSet(); return ok }() {
		t.Errorf("the first column has no statistics: %v", err)
	}
	fr, err := pqarrow.NewFileReader(rdr, pqarrow.ArrowReadProperties{}, memory.NewGoAllocator())
	if err != nil {
		t.Fatal(err)
	}
	table, err := fr.ReadTable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer table.Release()
	if got := table.Schema().String(); table.NumCols() != 6 || table.Schema().Field(4).Type.String() != "timestamp[us, tz=UTC]" {
		t.Errorf("the columns: %s", got)
	}
	ids := table.Column(0).Data()
	seen := int64(0)
	for _, chunk := range ids.Chunks() {
		a := chunk.(*array.Int64)
		for i := 0; i < a.Len(); i++ {
			if a.Value(i) != seen {
				t.Fatalf("row %d holds id %d", seen, a.Value(i))
			}
			seen++
		}
	}
}

func TestABatchGivenUpAndTheFilesOfAKilledPodLeaveNothing(t *testing.T) {
	dir := t.TempDir()
	w, err := Create(dir, decoder(t))
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Append(message(1))
	w.Drop()
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 0 {
		t.Errorf("a dropped batch left %v", left)
	}
	// a pod killed while it wrote, and one killed between its upload and its commit
	for _, name := range []string{"batch-1.parquet", "batch-22.parquet"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	other := filepath.Join(dir, "not-a-batch.txt")
	_ = os.WriteFile(other, []byte("kept"), 0o600)
	if err := Clean(dir); err != nil {
		t.Fatal(err)
	}
	left, _ = filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 1 || left[0] != other {
		t.Errorf("after the cleaning: %v", left)
	}
}

func TestTheFileOfMessagesSetAsideIsGivenUpAndCleanedLikeTheBatchs(t *testing.T) {
	dir := t.TempDir()
	w, err := CreateRejects(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Append(rows.Message{Partition: 0, Offset: 1, Value: []byte("x")}, &rows.Mismatch{Reason: "it is not JSON"}); err != nil {
		t.Fatal(err)
	}
	w.Drop()
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if _, err := CreateRejects(dir); err != nil { // a killed pod's
		t.Fatal(err)
	}
	if err := Clean(dir); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Fatalf("a killed pod's file stays: %v", left)
	}
}
