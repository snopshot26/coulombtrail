package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReportAliasParent(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	child := filepath.Join(sub, "child")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(child, link); err != nil {
		t.Skip(err)
	}
	input := filepath.Join(sub, "input.csv")
	const csv = "Time(s),Current(uA)\n0,1\n1,1\n"
	if err := os.WriteFile(input, []byte(csv), 0644); err != nil {
		t.Fatal(err)
	}
	code, err := run([]string{"compare", "-html", link + "/../input.csv", input, input}, io.Discard)
	data, readErr := os.ReadFile(input)
	if readErr != nil || string(data) != csv || code != 2 || err == nil {
		t.Fatalf("output conflicts with source, expected exit 2 and original CSV, got %d, %v, %d bytes", code, err, len(data))
	}
}

func TestMissingReportAliasesAndStaging(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	child := filepath.Join(sub, "child")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(child, link); err != nil {
		t.Skip(err)
	}
	input := filepath.Join(dir, "input.csv")
	if err := os.WriteFile(input, []byte("Time(s),Current(uA)\n0,1\n1,1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(sub, "report")
	alias := link + "/../report"
	code, err := run([]string{"compare", "-html", alias, "-json", target, input, input}, io.Discard)
	if _, statErr := os.Stat(target); code != 2 || err == nil || !os.IsNotExist(statErr) {
		t.Fatalf("expected alias error before writing: %d, %v, %v", code, err, statErr)
	}
	err = save(alias, func(w io.Writer) error {
		entries, err := filepath.Glob(filepath.Join(sub, ".coulombtrail-*"))
		if err != nil || len(entries) != 1 {
			t.Fatalf("expected staged report in destination directory: %v, %v", entries, err)
		}
		_, err = io.WriteString(w, "report")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "report" {
		t.Fatalf("wrong destination: %q, %v", data, err)
	}
}

func TestDanglingReportAlias(t *testing.T) {
	dir := t.TempDir()
	target, alias := filepath.Join(dir, "target"), filepath.Join(dir, "alias")
	if err := os.Symlink(target, alias); err != nil {
		t.Skip(err)
	}
	if err := checkPaths([]string{dir, dir, target, alias}, 2); err == nil {
		t.Fatal("accepted dangling alias of missing report")
	}
}
