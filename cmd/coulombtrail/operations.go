package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	trail "github.com/snopshot26/coulombtrail"
)

const operationHeader = "side,index,start_s,end_s,duration_s,charge_uc,complete,clipped_start,clipped_end\n"

// Only fixed side labels, numbers and booleans enter this CSV. Append directly
// into the writer buffer and keep enough digits for exact float64 round trips.
func writeOperation(w *bufio.Writer, e trail.OperationEvent) error {
	row := append(w.AvailableBuffer(), e.Side...)
	row = strconv.AppendInt(append(row, ','), int64(e.Index), 10)
	for _, value := range [...]float64{e.StartS, e.EndS, e.DurationS, e.ChargeUC} {
		row = strconv.AppendFloat(append(row, ','), value, 'g', -1, 64)
	}
	for _, value := range [...]bool{e.Complete, e.ClippedStart, e.ClippedEnd} {
		row = strconv.AppendBool(append(row, ','), value)
	}
	_, err := w.Write(append(row, '\n'))
	return err
}

func streamOperations(ctx context.Context, dst io.Writer, before, after string, opts trail.Options) (*trail.Report, error) {
	w := bufio.NewWriterSize(dst, 64*1024)
	if _, err := w.WriteString(operationHeader); err != nil {
		return nil, err
	}
	r, err := trail.CompareContext(ctx, before, after, opts, func(e trail.OperationEvent) error {
		return writeOperation(w, e)
	})
	if err != nil {
		return nil, err
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return r, nil
}

func compareOperations(ctx context.Context, path, before, after string, opts trail.Options, report func(*trail.Report) (int, error)) (int, error) {
	if err := ctx.Err(); err != nil {
		return 2, err
	}
	if _, err := os.Lstat(path); err == nil {
		return 2, fmt.Errorf("-operations: %q already exists", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return 2, err
	}
	dir, _ := splitReportPath(path)
	f, err := os.CreateTemp(dir, ".coulombtrail-*")
	if err != nil {
		return 2, err
	}
	defer os.Remove(f.Name())
	r, err := streamOperations(ctx, f, before, after, opts)
	if err := errors.Join(err, f.Close()); err != nil {
		return 2, err
	}
	code, err := report(r)
	if err != nil {
		return 2, err
	}
	if err := ctx.Err(); err != nil {
		return 2, err
	}
	// Unlike Rename, Link cannot replace a concurrent writer's new file.
	if err := os.Link(f.Name(), path); err != nil {
		return 2, fmt.Errorf("publish -operations (requires hard links): %w", err)
	}
	return code, nil
}
