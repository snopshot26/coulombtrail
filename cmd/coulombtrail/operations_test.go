package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	trail "github.com/snopshot26/coulombtrail"
)

func operationInput(t *testing.T, dir string, count int) string {
	t.Helper()
	path := filepath.Join(dir, "input.csv")
	var b bytes.Buffer
	fmt.Fprintln(&b, "Time(s),D0,Current(uA)")
	for i := 0; i <= count*2; i++ {
		fmt.Fprintf(&b, "%d,%d,-2\n", i, i%2)
	}
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func noOperationFiles(t *testing.T, dir, path string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, ".coulombtrail-*"))
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected final journal", path, err)
	}
}

func TestOperationsCLI(t *testing.T) {
	dir := t.TempDir()
	input := operationInput(t, dir, 50)
	path := filepath.Join(dir, "events.csv")
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"-budget-uc", "0"}, 0},
		{[]string{"-budget-uc", "-1"}, 1},
		{[]string{"-expect-operations", "51"}, 3},
	} {
		args := append([]string{"compare", "-marker", "D0", "-json", "-"}, tc.args...)
		var original, got bytes.Buffer
		if code, err := run(append(args, input, input), &original); err != nil || code != tc.want {
			t.Fatal(code, err)
		}
		noOperationFiles(t, dir, path)
		args = append(args, "-operations", path, input, input)
		if code, err := run(args, &got); err != nil || code != tc.want || !bytes.Equal(original.Bytes(), got.Bytes()) {
			t.Fatal(code, err)
		}
		data, err := os.ReadFile(path)
		if err != nil || bytes.Count(data, []byte("\n")) != 101 ||
			!bytes.HasPrefix(data, []byte(operationHeader+"before,1,1,2,1,-2,true,false,false\n")) ||
			!bytes.HasSuffix(data, []byte("after,50,99,100,1,-2,true,false,false\n")) {
			t.Fatal("journal changed", err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOperationsPathConflicts(t *testing.T) {
	dir := t.TempDir()
	input := operationInput(t, dir, 1)
	path := filepath.Join(dir, "events.csv")
	existing := filepath.Join(dir, "existing")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	conditions := filepath.Join("..", "..", "examples", "conditions", "demo.json")
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		code, err := run(append(args, input, input), &out)
		if code != 2 || err == nil || out.Len() != 0 {
			t.Fatal(args, code, err)
		}
		noOperationFiles(t, dir, path)
	}
	reject("compare", "-operations", path)
	reject("batch", "-marker", "D0", "-operations", path)
	for _, args := range [][]string{
		{""}, {"-"}, {input}, {dir}, {existing}, {filepath.Join(dir, "missing", "file")},
		{path, "-operations", existing}, {path, "-json", path}, {path, "-html", path},
		{conditions, "-conditions", conditions}, {path, "-conditions", conditions},
		{path, "-keysight"},
	} {
		reject(append([]string{"compare", "-marker", "D0", "-operations"}, args...)...)
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != "keep" {
		t.Fatal(string(got), err)
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Link(input, alias); err != nil {
		t.Fatal(err)
	}
	reject("compare", "-marker", "D0", "-operations", alias)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	reject("compare", "-marker", "D0", "-operations", path, "-html", filepath.Join(link, "events.csv"))
	dangling := filepath.Join(dir, "dangling")
	if err := os.Symlink(path, dangling); err != nil {
		t.Fatal(err)
	}
	reject("compare", "-marker", "D0", "-operations", dangling)
}

type operationWriter func([]byte) (int, error)

func (w operationWriter) Write(p []byte) (int, error) { return w(p) }

func TestOperationWriteFailure(t *testing.T) {
	for _, count := range []int{1, 3000} { // Final flush and mid-stream.
		dir := t.TempDir()
		path := filepath.Join(dir, "events.csv")
		input := operationInput(t, dir, count)
		short := operationWriter(func(p []byte) (int, error) { return len(p) - 1, nil })
		opts := trail.Options{Marker: "D0"}
		r, err := streamOperations(context.Background(), short, input, input, opts)
		if r != nil || !errors.Is(err, io.ErrShortWrite) {
			t.Fatal(count, err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		r, err = streamOperations(ctx, operationWriter(func(p []byte) (int, error) {
			cancel()
			return len(p), nil
		}), input, input, opts)
		cancel()
		if r != nil || !errors.Is(err, context.Canceled) {
			t.Fatal(count, err)
		}
		for _, json := range []string{"", "-"} {
			code, err := run([]string{"compare", "-marker", "D0", "-operations", path, "-json", json, input, input}, short)
			if code != 2 || !errors.Is(err, io.ErrShortWrite) {
				t.Fatal(code, err)
			}
			noOperationFiles(t, dir, path)
		}
	}
}

func TestOperationPublish(t *testing.T) {
	dir := t.TempDir()
	input := operationInput(t, dir, 1)
	path := filepath.Join(dir, "events.csv")
	for _, when := range []string{"before", "publish", "race"} {
		ctx, cancel := context.WithCancel(context.Background())
		if when == "before" {
			cancel()
		}
		code, err := compareOperations(ctx, path, input, input, trail.Options{Marker: "D0"}, func(*trail.Report) (int, error) {
			if _, err := os.Stat(path); !os.IsNotExist(err) || when == "before" {
				t.Fatal(when, err)
			}
			if when == "race" {
				if err := os.WriteFile(path, []byte("winner"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				cancel()
			}
			return 3, nil
		})
		cancel()
		if code != 2 || err == nil {
			t.Fatal(code, err)
		}
		if when == "race" {
			if got, e := os.ReadFile(path); e != nil || string(got) != "winner" || !errors.Is(err, os.ErrExist) {
				t.Fatal(string(got), e, err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		noOperationFiles(t, dir, path)
	}
}
