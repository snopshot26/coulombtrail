package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestGate(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.csv"), filepath.Join(dir, "b.csv")
	write := func(path string, u, n int) {
		var data bytes.Buffer
		fmt.Fprintln(&data, "Time(s),Current(uA)")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&data, "%d,%d\n", i, u)
		}
		if err := os.WriteFile(path, data.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(a, 2, 100)
	write(b, 3, 100)
	for _, c := range []struct {
		limit string
		want  int
	}{{"1", 0}, {"0", 1}, {"NaN", 2}, {"bad", 2}} {
		var out bytes.Buffer
		code, err := run([]string{"compare", "-budget-ua", c.limit, "-json", "-", a, b}, &out)
		if code != c.want || (code < 2 && (!json.Valid(out.Bytes()) || err != nil)) {
			t.Fatalf("budget %s: %d, %v", c.limit, code, err)
		}
	}
	write(b, 3, 10)
	var out bytes.Buffer
	if code, err := run([]string{"compare", "-budget-ua", "0", a, b}, &out); code != 3 || err != nil {
		t.Fatalf("expected review, got %d %v", code, err)
	}
	if _, err := run([]string{"compare", "-html", a, a, b}, &out); err == nil {
		t.Fatal("input overwrite accepted")
	}
}
