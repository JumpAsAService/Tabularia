package part

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/compress"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// The columns of the file of the messages set aside (docs/specs/stream-rejects.md).
const (
	RejectColumn = "_column" // the column that did not fit; empty when the message is not a JSON object
	ValueColumn  = "_value"  // the whole message
	ReasonColumn = "_reason"
)

var rejectSchema = arrow.NewSchema([]arrow.Field{
	{Name: rows.PartitionColumn, Type: arrow.PrimitiveTypes.Int32},
	{Name: rows.OffsetColumn, Type: arrow.PrimitiveTypes.Int64},
	{Name: rows.TimestampColumn, Type: &arrow.TimestampType{Unit: arrow.Microsecond, TimeZone: "UTC"}},
	{Name: rows.KeyColumn, Type: arrow.BinaryTypes.String, Nullable: true},
	{Name: ValueColumn, Type: arrow.BinaryTypes.String},
	{Name: RejectColumn, Type: arrow.BinaryTypes.String},
	{Name: ReasonColumn, Type: arrow.BinaryTypes.String},
}, nil)

// Rejects is the second file of a batch: the messages that did not fit, each whole with the
// column and the reason.
type Rejects struct {
	path    string
	file    *os.File
	out     *pqarrow.FileWriter
	builder *array.RecordBuilder
	built   int
	count   int64
}

// CreateRejects opens the file of the messages set aside by a new batch in dir.
func CreateRejects(dir string) (*Rejects, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "rejected-*.parquet")
	if err != nil {
		return nil, err
	}
	props := parquet.NewWriterProperties(parquet.WithCompression(compress.Codecs.Zstd), parquet.WithMaxRowGroupLength(rowGroupRows),
		parquet.WithDictionaryDefault(true), parquet.WithStats(true))
	out, err := pqarrow.NewFileWriter(rejectSchema, f, props, pqarrow.DefaultWriterProps())
	if err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return nil, err
	}
	return &Rejects{path: f.Name(), file: f, out: out, builder: array.NewRecordBuilder(memory.NewGoAllocator(), rejectSchema)}, nil
}

// Append adds a message that did not fit.
func (w *Rejects) Append(m rows.Message, why *rows.Mismatch) error {
	b := w.builder
	b.Field(0).(*array.Int32Builder).Append(m.Partition)
	b.Field(1).(*array.Int64Builder).Append(m.Offset)
	b.Field(2).(*array.TimestampBuilder).Append(arrow.Timestamp(m.Timestamp.UnixMicro()))
	if m.Key == nil || !utf8.Valid(m.Key) {
		b.Field(3).AppendNull()
	} else {
		b.Field(3).(*array.StringBuilder).Append(string(m.Key))
	}
	b.Field(4).(*array.StringBuilder).Append(strings.ToValidUTF8(string(m.Value), "�"))
	b.Field(5).(*array.StringBuilder).Append(why.Column)
	b.Field(6).(*array.StringBuilder).Append(why.Reason)
	w.built++
	w.count++
	if w.built >= chunkRows {
		return w.flush()
	}
	return nil
}

func (w *Rejects) flush() error {
	if w.built == 0 {
		return nil
	}
	rec := w.builder.NewRecord()
	defer rec.Release()
	w.built = 0
	return w.out.WriteBuffered(rec)
}

// Count is the messages set aside so far.
func (w *Rejects) Count() int64 { return w.count }

// Close ends the file and gives its path and its size. The file is the caller's to remove.
func (w *Rejects) Close() (string, int64, error) {
	if err := w.flush(); err != nil {
		w.Drop()
		return "", 0, err
	}
	w.builder.Release()
	if err := w.out.Close(); err != nil {
		_ = os.Remove(w.path)
		return "", 0, err
	}
	info, err := os.Stat(w.path)
	if err != nil {
		return "", 0, err
	}
	return w.path, info.Size(), nil
}

// Drop gives the file up: nothing of it stays on disk.
func (w *Rejects) Drop() {
	w.builder.Release()
	_ = w.out.Close()
	_ = os.Remove(w.path)
}

// cleanRejects removes the files of the messages set aside that a killed pod left in dir.
func cleanRejects(dir string) error {
	left, err := filepath.Glob(filepath.Join(dir, "rejected-*.parquet"))
	if err != nil {
		return err
	}
	for _, p := range left {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
