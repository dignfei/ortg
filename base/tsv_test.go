package base

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testHeader = "#====T====\n#A层级: E入口 L底层\n#B模块: ST存储 CL命令行\n#D特征: T-TSV J-JSON\n#E规模: L大 M中 S小 T微"

func TestTableRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), TableName)
	tb := newTable(p, testHeader)
	tb.cfg.set("ignore_dirs", []string{"build"})
	tb.cfg.set("custom", map[string]any{"keep": true})
	if err := tb.upsert(&record{Path: "b/x.go", CRC: 0xdeadbeef, Outline: "x.go[7 L ST T]: Role:a | Uses:- | API:- | Constraints:-", OutlineTime: Now()}); err != nil {
		t.Fatal(err)
	}
	if err := tb.upsert(&record{Path: "a.go", Target: "a.go[9 E ST L]: Role:b | Uses:- | API:- | Constraints:-", TargetTime: Now(), TargetDelete: false}); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(p)
	got, err := openTable(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.header != testHeader || len(got.rows) != 2 || got.rows["b/x.go"].CRC != 0xdeadbeef {
		t.Fatalf("round trip lost data: %+v", got.rows["b/x.go"])
	}
	if !strings.Contains(string(first), `"custom"`) || got.cfg.strings("ignore_dirs")[0] != "build" {
		t.Fatal("config not preserved")
	}
	if err := got.save(); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(p)
	if string(first) != string(second) {
		t.Fatal("save is not byte-stable")
	}
	if !strings.HasPrefix(string(first), tsvVersionLine+"\n") || strings.Index(string(first), "a.go\t") > strings.Index(string(first), "b/x.go\t") {
		t.Fatal("file outlines and plans must be sorted by path within their group")
	}
}

func TestTableSaveGroupsRows(t *testing.T) {
	p := filepath.Join(t.TempDir(), TableName)
	tb := newTable(p, testHeader)
	tb.cfg.set("observe_files", []string{"a-observed.go", "b-observed.go", "observe/**"})
	tb.cfg.set("ignore_files", []string{"c-excluded.go"})
	tb.cfg.set("keep_files", []string{"d-folder/keep.go", "observe/keep.go"})
	line := func(name string) string {
		return name + "[7 L ST T]: Role:fixture | Uses:- | API:- | Constraints:-"
	}
	for _, r := range []*record{
		{Path: "a-observed.go", CRC: 1, Mtime: Now()},
		{Path: "b-observed.go", CRC: 2, Outline: line("b-observed.go"), OutlineTime: Now()},
		{Path: "c-excluded.go", Outline: line("c-excluded.go")},
		{Path: "d-folder", Outline: line("d-folder/")},
		{Path: "d-folder/keep.go", Outline: line("keep.go")},
		{Path: "e-bare.go"},
		{Path: "f-ignored.go", Ignored: true, Outline: line("f-ignored.go")},
		{Path: "g-dir-plan", Target: line("g-dir-plan/"), TargetTime: Now()},
		{Path: "h-delete.go", TargetDelete: true, TargetTime: Now()},
		{Path: "i-plan.go", Target: line("i-plan.go"), TargetTime: Now()},
		{Path: "observe/keep.go", Outline: line("keep.go")},
		{Path: "z-main.go", Outline: line("z-main.go")},
	} {
		tb.rows[r.Path] = r
	}

	main, _ := tb.marshal()
	head, _, _ := strings.Cut(string(main), ColumnHeader()+"\n")
	head += ColumnHeader() + "\n"
	var legacy strings.Builder
	legacy.WriteString(head)
	for _, r := range tb.list() {
		legacy.WriteString(formatRow(r) + "\n")
	}
	if err := os.WriteFile(p, []byte(legacy.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	old, err := openTable(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.batch(func() error { return nil }); err != nil {
		t.Fatal(err)
	}

	group := func(paths ...string) string {
		var out strings.Builder
		for _, rel := range paths {
			out.WriteString(formatRow(tb.rows[rel]) + "\n")
		}
		return out.String()
	}
	want := head + strings.Join([]string{
		group("h-delete.go", "i-plan.go", "observe/keep.go", "z-main.go"),
		group("d-folder", "g-dir-plan"),
		group("e-bare.go"),
		group("b-observed.go", "d-folder/keep.go"),
		group("c-excluded.go", "f-ignored.go"),
	}, "\n")
	if got, err := os.ReadFile(p); err != nil || string(got) != want {
		t.Fatalf("unexpected grouped table: %v\n%s\nwant:\n%s", err, got, want)
	}
	if backup, err := os.ReadFile(p + ".bak"); err != nil || string(backup) != legacy.String() {
		t.Fatalf("expected original path-sorted table in backup: %v", err)
	}
	if reopened, err := openTable(p); err != nil || len(reopened.rows) != len(tb.rows) {
		t.Fatalf("grouped table must remain readable: %v", err)
	}
	snapshots, _, err := readFingerprints(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshots.forTable([]byte(want)); got == nil || len(got.Rows) != 1 ||
		got.Rows[0].Path != "a-observed.go" || got.Rows[0].CRC != 1 ||
		got.Rows[0].Mtime != tb.rows["a-observed.go"].Mtime.Unix() {
		t.Fatalf("the pure observation and its old baseline must move to the side table: %+v", got)
	}
}

func TestTableFingerprintSnapshotsAcrossSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), TableName)
	tb := newTable(p, testHeader)
	tb.cfg.set("observe_files", []string{"watch.go"})
	if err := tb.upsert(&record{Path: "watch.go", CRC: 1, Mtime: Now()}); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	tb.header += "\n#changed"
	tb.rows["watch.go"].CRC = 2
	next, rows := tb.marshal()
	if err := publishFingerprints(p, old, next, rows); err != nil {
		t.Fatal(err)
	}
	// The side table already reached disk, but the main-table rename has not.
	before, err := openTable(p)
	if err != nil || before.rows["watch.go"] == nil || before.rows["watch.go"].CRC != 1 {
		t.Fatalf("staging a new side table must leave the previous baseline visible: %v", err)
	}
	if err := AtomicWrite(p, next); err != nil {
		t.Fatal(err)
	}
	after, err := openTable(p)
	if err != nil || after.rows["watch.go"] == nil || after.rows["watch.go"].CRC != 2 {
		t.Fatalf("the committed TSV must select the staged baseline: %v", err)
	}
	peer, err := openTable(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := after.batch(func() error {
		after.rows["watch.go"].CRC = 3
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if main, err := os.ReadFile(p); err != nil || string(main) != string(next) {
		t.Fatalf("an observation-only write must leave the main TSV unchanged: %v", err)
	}
	if err := peer.batch(func() error {
		if r := peer.rows["watch.go"]; r == nil || r.CRC != 3 {
			t.Fatalf("a new writer must see the concurrent side-only confirmation: %+v", r)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRenameLegacyFingerprintTable(t *testing.T) {
	root := t.TempDir()
	main := filepath.Join(root, TableName)
	side := filepath.Join(root, "ortg.tsv.crc32.bin")
	legacy := filepath.Join(root, ".ortg.tsv.crc32.bin")
	tb := newTable(main, testHeader)
	tb.cfg.set("observe_files", []string{"watch.go"})
	if err := tb.upsert(&record{Path: "watch.go", CRC: 7, Mtime: Now()}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(side, legacy); err != nil {
		t.Fatal(err)
	}
	oldMain, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	oldSide, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := openTable(main)
	if err != nil || loaded.rows["watch.go"] == nil || loaded.rows["watch.go"].CRC != 7 {
		t.Fatalf("must read the old filename before migration: %v", err)
	}
	if _, err := os.Stat(side); !os.IsNotExist(err) {
		t.Fatalf("opening must leave the legacy file in place: %v", err)
	}
	if err := loaded.batch(func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(side); err != nil || string(got) != string(oldSide) {
		t.Fatalf("renaming must preserve the complete side table: %v", err)
	}
	if got, err := os.ReadFile(main); err != nil || string(got) != string(oldMain) {
		t.Fatalf("renaming the side table must leave the main table untouched: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("the legacy filename must be gone after migration: %v", err)
	}
}

func TestTableRejectsCorrupt(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"no version": "#x\n\n{}\n\n" + strings.Join(columns, "\t") + "\n",
		"no columns": tsvVersionLine + "\n#x\n\n{}\n\nfoo\n",
		"bad cols":   tsvVersionLine + "\n\n{}\n\n" + strings.Join(columns, "\t") + "\na\tzz\t0\t0\t\t\t\t\t\t0\n",
		"dup path":   tsvVersionLine + "\n\n{}\n\n" + strings.Join(columns, "\t") + "\na\t00000000\t0\t0\t\t\t\t\t\t0\na\t00000000\t0\t0\t\t\t\t\t\t0\n",
	}
	for name, body := range cases {
		p := filepath.Join(dir, name+".tsv")
		os.WriteFile(p, []byte(body), 0o644)
		if _, err := openTable(p); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
	tb := newTable("", "")
	if err := tb.upsert(&record{Path: "a", Outline: "has\ttab"}); err == nil {
		t.Error("tab in cell must be rejected")
	}
}

func TestTableToleratesBOMAndCRLF(t *testing.T) {
	p := filepath.Join(t.TempDir(), TableName)
	body := "\uFEFF" + tsvVersionLine + "\r\n#A层级: E\r\n\r\n{}\r\n\r\n" + strings.Join(columns, "\t") + "\r\na\t00000001\t0\t0\t\t\t\t\t\t\t0\r\n"
	os.WriteFile(p, []byte(body), 0o644)
	tb, err := openTable(p)
	if err != nil || tb.rows["a"] == nil || tb.rows["a"].CRC != 1 {
		t.Fatalf("BOM/CRLF input rejected: %v", err)
	}
}

func TestBatchSavesOnceAndLocks(t *testing.T) {
	p := filepath.Join(t.TempDir(), TableName)
	tb := newTable(p, testHeader)
	if err := tb.save(); err != nil {
		t.Fatal(err)
	}
	err := tb.batch(func() error {
		if _, err := os.Stat(p + ".lock"); err != nil {
			t.Error("lock file missing inside batch")
		}
		tb.upsert(&record{Path: "a"})
		return os.ErrInvalid
	})
	if err == nil {
		t.Fatal("batch error must propagate")
	}
	got, _ := openTable(p)
	if len(got.rows) != 0 {
		t.Fatal("failed batch must not persist rows")
	}
	if _, err := os.Stat(p + ".lock"); err == nil {
		t.Fatal("lock not released")
	}
}

func TestSaveSkipsUnchangedAndKeepsBackup(t *testing.T) {
	p := filepath.Join(t.TempDir(), TableName)
	tb := newTable(p, testHeader)
	if err := tb.save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".bak"); err == nil {
		t.Fatal("first save must not create a backup")
	}
	st1, _ := os.Stat(p)
	if err := tb.save(); err != nil {
		t.Fatal(err)
	}
	st2, _ := os.Stat(p)
	if !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("unchanged content must not be rewritten")
	}
	tb.upsert(&record{Path: "a"})
	bak, err := os.ReadFile(p + ".bak")
	if err != nil || strings.Contains(string(bak), "\na\t") {
		t.Fatalf("backup must hold the previous content: %v", err)
	}
}
