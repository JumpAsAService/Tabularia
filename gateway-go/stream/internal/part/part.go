// Package part writes the rows of a batch as one Parquet file on the pod's own disk
// (docs/specs/stream-service.md): the rows go to the file a few thousand at a time, so the
// memory holds what was not written yet, never the batch.
package part

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/compress"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// rowGroupRows is DuckDB's own row group, the one a compaction writes.
const rowGroupRows = 122_880

// chunkRows are the rows built in memory before they go to the file.
const chunkRows = 8192

// Writer is the file of a batch being written.
type Writer struct {
	path    string
	file    *os.File
	out     *pqarrow.FileWriter
	builder *array.RecordBuilder
	dec     *rows.Decoder
	built   int
	rows    int64
}

// Create opens the file of a new batch in dir.
func Create(dir string, dec *rows.Decoder) (*Writer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "batch-*.parquet")
	if err != nil {
		return nil, err
	}
	props := parquet.NewWriterProperties(parquet.WithCompression(compress.Codecs.Zstd), parquet.WithMaxRowGroupLength(rowGroupRows),
		parquet.WithDictionaryDefault(true), parquet.WithStats(true))
	out, err := pqarrow.NewFileWriter(dec.Schema, f, props, pqarrow.DefaultWriterProps())
	if err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return nil, err
	}
	return &Writer{path: f.Name(), file: f, out: out, builder: array.NewRecordBuilder(memory.NewGoAllocator(), dec.Schema), dec: dec}, nil
}

// Append adds a message as a row; a *rows.Mismatch adds nothing.
func (w *Writer) Append(m rows.Message) error {
	if err := w.dec.Append(w.builder, m); err != nil {
		return err
	}
	w.built++
	w.rows++
	if w.built >= chunkRows {
		return w.flush()
	}
	return nil
}

func (w *Writer) flush() error {
	if w.built == 0 {
		return nil
	}
	rec := w.builder.NewRecord()
	defer rec.Release()
	w.built = 0
	return w.out.WriteBuffered(rec)
}

// Rows are the rows appended so far.
func (w *Writer) Rows() int64 { return w.rows }

// Close ends the file and gives its path and its size. The file is the caller's to remove.
func (w *Writer) Close() (string, int64, error) {
	if err := w.flush(); err != nil {
		w.Drop()
		return "", 0, err
	}
	w.builder.Release()
	if err := w.out.Close(); err != nil { // closes the file too
		_ = os.Remove(w.path)
		return "", 0, err
	}
	info, err := os.Stat(w.path)
	if err != nil {
		return "", 0, err
	}
	return w.path, info.Size(), nil
}

// Drop gives the batch up: nothing of it stays on disk.
func (w *Writer) Drop() {
	w.builder.Release()
	_ = w.out.Close()
	_ = os.Remove(w.path)
}

// Clean removes the batch files a pod that was killed left in dir.
func Clean(dir string) error {
	left, err := filepath.Glob(filepath.Join(dir, "batch-*.parquet"))
	if err != nil {
		return err
	}
	for _, p := range left {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("a batch file left behind could not be removed: %w", err)
		}
	}
	return cleanRejects(dir)
}
