package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ortg/base"
)

func TestFolderOutlineDelivery(t *testing.T) {
	useTestMCPSession(t)
	root := updateRepo(t, "host.go", "library/plain.go", "library/nested/kept.go", "library/nested/gone.go", "library-extra/public.go")
	for i := range 256 {
		writeFile(t, filepath.Join(root, "library", fmt.Sprintf("hidden_%03d.go", i)), "package sample")
	}
	if _, err := scanWithHeader(); err != nil {
		t.Fatal(err)
	}
	if _, err := Header("", nil, nil, []string{"library/**"}, nil, nil, nil, "task"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"host.go", "library/plain.go", "library/nested/kept.go", "library/nested/gone.go"} {
		if _, err := Update(p, updateLine(p, "existing knowledge")); err != nil {
			t.Fatal(err)
		}
	}
	line := "library/[3 L ST T]: Role:library boundary | Uses:- | API:- | Constraints:read the folder outline"
	if msg, failed := nativeUpdate(t, root, map[string]any{"path": "library/", "outline": line}); failed {
		t.Fatal(msg)
	}
	x := mustOpen(t, root)
	if !slices.Contains(x.Config().ObserveDirs, "library") || !slices.Contains(x.Config().KeepFiles, "library/**") {
		t.Fatalf("directory submission must add observation without removing user settings: %+v", x.Config())
	}
	before, _ := x.Inspect("library/nested/kept.go")
	if before.OutlineToken == "" {
		t.Fatal("the existing child fingerprint must remain stored")
	}
	writeFile(t, filepath.Join(root, "library/plain.go"), "changed plain")
	writeFile(t, filepath.Join(root, "library/nested/kept.go"), "changed kept")
	writeFile(t, filepath.Join(root, "library/new_child.go"), "new child")
	if err := os.Remove(filepath.Join(root, "library/nested/gone.go")); err != nil {
		t.Fatal(err)
	}
	call := func(name string, args map[string]any) map[string]any {
		return map[string]any{"method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}
	}
	status := nativeMCP(t, root, call("ortg_status", map[string]any{}))[0].Result.Content[0].Text
	if !strings.Contains(status, "观察变动 2: library/ (2)") || !strings.Contains(status, "已删除待确认 1: library/ (1)") || !strings.Contains(status, "library-extra/public.go") || len(status) > 4096 {
		t.Fatalf("status must preserve counts and ordinary inventory, with folder summaries: %s", status)
	}
	assertHidden := func(text string) {
		t.Helper()
		for _, name := range []string{"plain.go", "kept.go", "gone.go", "new_child.go", "hidden_"} {
			if strings.Contains(text, name) {
				t.Fatalf("folder-owned filename %q leaked: %s", name, text)
			}
		}
	}
	assertHidden(status)
	x = mustOpen(t, root)
	after, _ := x.Inspect("library/nested/kept.go")
	if after.OutlineToken != before.OutlineToken || after.ContentToken == before.ContentToken {
		t.Fatal("status must detect changed content without acknowledging its fingerprint")
	}
	if _, ok := x.Row("library/new_child.go"); !ok {
		t.Fatal("new observed files must retain a local fingerprint row")
	}
	nested := "nested/[3 L CL T]: Role:nested boundary | Uses:- | API:- | Constraints:nearest folder"
	if msg, failed := nativeUpdate(t, root, map[string]any{"path": "library/nested", "outline": nested}); failed {
		t.Fatal(msg)
	}
	// Old tables and explicit configuration resets still obey folder ownership.
	if _, err := Header("", nil, nil, nil, []string{}, []string{"!library/**"}, nil); err != nil {
		t.Fatal(err)
	}
	requests := []map[string]any{call("ortg_status", map[string]any{})}
	for _, args := range []map[string]any{{}, {"force": true}, {"module": "*", "force": true}, {"module": "ST", "force": true}, {"module": "CL", "force": true}} {
		requests = append(requests, call("ortg_overview", args))
	}
	replies := nativeMCP(t, root, requests...)
	for i, reply := range replies {
		if reply.Result.IsError {
			t.Fatalf("request %d failed: %+v", i, reply)
		}
		assertHidden(reply.Result.Content[0].Text)
	}
	status = replies[0].Result.Content[0].Text
	if !strings.Contains(status, "观察变动 2: library/ (1), library/nested/ (1)") || !strings.Contains(status, "已删除待确认 1: library/nested/ (1)") {
		t.Fatalf("nested folders must own their nearest descendants: %s", status)
	}
	if !strings.Contains(replies[4].Result.Content[0].Text, line) || !strings.Contains(replies[5].Result.Content[0].Text, nested) {
		t.Fatal("folder outlines must still travel with their respective modules")
	}
	if readOnly, err := Status(); err != nil {
		t.Fatal(err)
	} else {
		assertHidden(readOnly)
		if !strings.Contains(readOnly, "library/nested/ (1)") {
			t.Fatal("read-only CLI status must share the same folder summaries")
		}
	}
	if msg, failed := nativeUpdate(t, root, map[string]any{"path": "library/nested/kept.go", "outline": updateLine("kept.go", "new")}); !failed || !strings.Contains(msg, "目录纲要 library/nested/") {
		t.Fatalf("keep_files must not reopen per-file outline submission: %t %s", failed, msg)
	}
	pre := HookReply("pre", base.HookInput{Cwd: root, SessionID: "folder-owner", FilePath: filepath.Join(root, "library/nested/kept.go")})
	if !strings.Contains(pre, nested) || strings.Contains(pre, "existing knowledge") {
		t.Fatalf("pre hook must inject only the nearest directory outline: %s", pre)
	}
	if post := HookReply("post", base.HookInput{Cwd: root, SessionID: "folder-owner", FilePath: filepath.Join(root, "library/nested/kept.go")}); post != "" {
		t.Fatalf("folder-owned children must not acquire individual update obligations: %s", post)
	}
}

func TestFolderOutlineAtomic(t *testing.T) {
	root := updateRepo(t, "a.go", "package lib/x.go", "other/y.go")
	if _, err := scanWithHeader(); err != nil {
		t.Fatal(err)
	}
	if _, err := Header("", nil, nil, nil, []string{"other", "!package lib"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	line := "package lib/[3 L ST T]: Role:package boundary | Uses:- | API:- | Constraints:-"
	dir := "package lib " + line
	child := "package lib/x.go " + updateLine("x.go", "child")
	rootLine := "./[3 L ST T]: Role:root boundary | Uses:- | API:- | Constraints:-"
	rootDir := ". " + rootLine
	for _, items := range [][]string{
		{dir, "a.go invalid outline"},
		{dir, child},
		{child, dir},
		{rootDir, "a.go " + updateLine("a.go", "source")},
		{"a.go " + updateLine("a.go", "source"), rootDir},
	} {
		before, err := os.ReadFile(filepath.Join(root, base.TableName))
		if err != nil {
			t.Fatal(err)
		}
		backup, err := os.ReadFile(filepath.Join(root, base.TableName+".bak"))
		if err != nil {
			t.Fatal(err)
		}
		if msg, failed := nativeUpdate(t, root, map[string]any{"items": items}); !failed {
			t.Fatalf("invalid or conflicting directory batch must fail: %s", msg)
		}
		after, _ := os.ReadFile(filepath.Join(root, base.TableName))
		afterBackup, _ := os.ReadFile(filepath.Join(root, base.TableName+".bak"))
		if !bytes.Equal(before, after) || !bytes.Equal(backup, afterBackup) {
			t.Fatal("failed directory batch changed the table, config or backup")
		}
	}
	if msg, failed := nativeUpdate(t, root, map[string]any{"items": []string{"a.go " + updateLine("a.go", "source"), dir}}); failed {
		t.Fatal(msg)
	}
	x := mustOpen(t, root)
	if !slices.Equal(x.Config().ObserveDirs, []string{"other", "!package lib", "package lib"}) || !x.Observed("package lib/x.go", reconcileOpts) {
		t.Fatalf("directory observation must commit with the outline and follow prior exclusions: %+v", x.Config())
	}
	if row, _ := x.Row("package lib"); row.Outline != line {
		t.Fatalf("directory outline did not commit with observation: %+v", row)
	}
	if msg, failed := nativeUpdate(t, root, map[string]any{"path": "package lib/", "outline": line}); failed {
		t.Fatal(msg)
	}
	if cfg := mustOpen(t, root).Config(); len(cfg.ObserveDirs) != 3 {
		t.Fatalf("resubmitting a folder must not duplicate configuration: %+v", cfg)
	}
	if msg, failed := nativeUpdate(t, root, map[string]any{"path": ".", "outline": rootLine}); failed {
		t.Fatal(msg)
	}
	writeFile(t, filepath.Join(root, "a.go"), "changed root child")
	request := map[string]any{"method": "tools/call", "params": map[string]any{"name": "ortg_overview", "arguments": map[string]any{"module": "*", "force": true}}}
	text := nativeMCP(t, root, request)[0].Result.Content[0].Text
	if !strings.Contains(text, rootLine) || strings.Contains(text, "Role:source") || strings.Contains(text, "y.go") {
		t.Fatalf("the repository root is also a folder boundary: %s", text)
	}
	if status, err := StatusTool(); err != nil || !strings.Contains(status, "观察变动 1: ./ (1)") || strings.Contains(status, "a.go") {
		t.Fatalf("root-owned changes must remain grouped: %s, %v", status, err)
	}
}

func TestDirectoryLists(t *testing.T) {
	for _, role := range []string{"observe", "ignore"} {
		for _, mode := range []string{"task", "build", ""} {
			t.Run(role+"/"+mode, func(t *testing.T) {
				useTestMCPSession(t)
				dir := "docs/development"
				root := updateRepo(t, "host.go", dir+"/hidden_changed.go", dir+"/hidden_deleted.go", dir+"/guide.md", "docs/development-extra/public.go")
				for i := range 96 {
					writeFile(t, filepath.Join(root, dir, fmt.Sprintf("hidden_inventory_%03d.go", i)), "package sample")
				}
				if _, err := scanWithHeader(); err != nil {
					t.Fatal(err)
				}
				if _, err := Target(dir+"/hidden_planned.go", updateLine("hidden_planned.go", "planned"), false, ""); err != nil {
					t.Fatal(err)
				}
				var ignored, observed []string
				if role == "observe" {
					observed = []string{dir}
				} else {
					ignored = []string{dir}
				}
				keep := []string{dir + "/hidden_changed.go", dir + "/hidden_deleted.go", dir + "/hidden_new.go", dir + "/guide.md"}
				if _, err := Header("", ignored, nil, keep, observed, nil, nil, mode); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(root, dir, "hidden_changed.go"), "changed")
				writeFile(t, filepath.Join(root, dir, "hidden_new.go"), "new")
				if err := os.Remove(filepath.Join(root, dir, "hidden_deleted.go")); err != nil {
					t.Fatal(err)
				}
				call := func(name string, args map[string]any) map[string]any {
					return map[string]any{"method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}
				}
				requests := []map[string]any{call("ortg_status", map[string]any{})}
				for _, args := range []map[string]any{{}, {"force": true}, {"module": "*", "force": true}, {"module": "ST", "force": true}, {"module": "-", "force": true}} {
					requests = append(requests, call("ortg_overview", args))
				}
				for i, reply := range nativeMCP(t, root, requests...) {
					text := reply.Result.Content[0].Text
					if reply.Result.IsError || strings.Contains(text, "hidden_") || strings.Contains(text, "guide.md") {
						t.Fatalf("request %d expanded a protected directory: %s", i, text)
					}
					if i == 0 && (!strings.Contains(text, dir+"/ (") || len(text) > 4096) {
						t.Fatalf("status must summarize the directory with bounded output: %s", text)
					}
					if i == 3 && !strings.Contains(text, "public.go") {
						t.Fatal("directory rules must respect path component boundaries")
					}
				}
				if text, err := Status(); err != nil || strings.Contains(text, "hidden_") || strings.Contains(text, "guide.md") {
					t.Fatalf("CLI status expanded a protected directory: %s, %v", text, err)
				}
				x := mustOpen(t, root)
				if row, ok := x.Row(dir + "/hidden_changed.go"); !ok || row.Outline == "" || x.Excluded(row.Path, reconcileOpts) || x.Observed(row.Path, reconcileOpts) {
					t.Fatalf("keep_files must preserve scanning and maintenance while hiding bulk listings: %+v", row)
				}
				// File exceptions cannot restore bulk directory inventories.
				if _, err := Header("", nil, []string{"!" + dir + "/**"}, nil, nil, []string{"!" + dir + "/**"}, nil); err != nil {
					t.Fatal(err)
				}
				text := nativeMCP(t, root, call("ortg_overview", map[string]any{"module": "*", "force": true}))[0].Result.Content[0].Text
				if strings.Contains(text, "hidden_") || strings.Contains(text, "guide.md") {
					t.Fatalf("file exceptions reopened a directory inventory: %s", text)
				}
				// A directory-list negation explicitly removes that output scope.
				if _, err := Header("", []string{dir, "!" + dir}, nil, nil, []string{dir, "!" + dir}, nil, nil); err != nil {
					t.Fatal(err)
				}
				text = nativeMCP(t, root, call("ortg_overview", map[string]any{"module": "*", "force": true}))[0].Result.Content[0].Text
				if !strings.Contains(text, "hidden_changed.go") {
					t.Fatalf("directory-list negations must remain effective: %s", text)
				}
			})
		}
	}
}
