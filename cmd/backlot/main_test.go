package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backlot/internal/errs"
)

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := run(args, &buf); err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return buf.String()
}

func TestUsageWithoutArguments(t *testing.T) {
	if out := runCLI(t); !strings.Contains(out, "backlot <command>") {
		t.Fatalf("usage output = %q", out)
	}
}

func TestVersionCommand(t *testing.T) {
	if out := runCLI(t, "version"); !strings.HasPrefix(out, "backlot ") {
		t.Fatalf("version output = %q", out)
	}
}

func TestUnknownCommandIsRejected(t *testing.T) {
	var buf bytes.Buffer
	err := run([]string{"action"}, &buf)
	if !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("err = %v, want invalid", err)
	}
	if got := exitCode(err); got != 2 {
		t.Fatalf("exit code = %d, want 2", got)
	}
}

func TestZonesCommand(t *testing.T) {
	out := runCLI(t, "zones")
	for _, zone := range []string{"Z-DESERT", "Z-MIDEAST", "Z-OLDPORT"} {
		if !strings.Contains(out, zone) {
			t.Fatalf("zones output is missing %q: %q", zone, out)
		}
	}
	if !strings.Contains(out, "规划 212 栋 / 103000 ㎡") {
		t.Fatalf("zones output = %q", out)
	}
	if !strings.Contains(out, "待验收 3 栋") {
		t.Fatalf("zones output = %q", out)
	}
}

func TestStructuresCommand(t *testing.T) {
	all := runCLI(t, "structures")
	if strings.Count(all, "ST-000") != 12 {
		t.Fatalf("structures output should list twelve structures: %q", all)
	}

	zone := runCLI(t, "structures", "-zone", "Z-OLDPORT")
	if strings.Count(zone, "ST-000") != 2 {
		t.Fatalf("filtered structures output = %q", zone)
	}
	if !strings.Contains(zone, "accepted=true") || !strings.Contains(zone, "accepted=false") {
		t.Fatalf("filtered structures output = %q", zone)
	}
}

func TestReadinessCommand(t *testing.T) {
	ready := runCLI(t, "readiness", "-day", "SD-0001")
	if !strings.Contains(ready, "ready=true") {
		t.Fatalf("SD-0001 readiness = %q", ready)
	}

	blocked := runCLI(t, "readiness", "-day", "SD-0002")
	if !strings.Contains(blocked, "ready=false") {
		t.Fatalf("SD-0002 readiness = %q", blocked)
	}
	if !strings.Contains(blocked, "blocker: scene 22") {
		t.Fatalf("SD-0002 readiness = %q", blocked)
	}

	var buf bytes.Buffer
	if err := run([]string{"readiness"}, &buf); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("err = %v, want invalid", err)
	}
}

func TestStagesCommand(t *testing.T) {
	out := runCLI(t, "stages")
	if strings.Count(out, "号摄影棚") != 2 || !strings.Contains(out, "水下摄影棚") {
		t.Fatalf("stages output = %q", out)
	}
	if !strings.Contains(out, "候补 0 条") {
		t.Fatalf("stages output = %q", out)
	}
}

func TestBoxOfficeCommand(t *testing.T) {
	out := runCLI(t, "boxoffice")
	if !strings.Contains(out, "累计 5.00亿") {
		t.Fatalf("boxoffice output = %q", out)
	}
	if !strings.Contains(out, "正式上映 8 天") {
		t.Fatalf("boxoffice output = %q", out)
	}
	if strings.Count(out, "里程碑") != 3 {
		t.Fatalf("boxoffice output should list three milestones: %q", out)
	}
	if strings.Contains(out, "未达成") {
		t.Fatalf("the run totals five hundred million, so every milestone is reached: %q", out)
	}
	if !strings.Contains(out, "达成于 2026-08-08") {
		t.Fatalf("boxoffice output = %q", out)
	}

	var buf bytes.Buffer
	if err := run([]string{"boxoffice", "-production", "P-NOPE"}, &buf); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestWallCommand(t *testing.T) {
	out := runCLI(t, "wall")
	if !strings.Contains(out, "票房突破5.00亿") {
		t.Fatalf("wall output = %q", out)
	}
	if !strings.Contains(out, "已达成 3 个里程碑") {
		t.Fatalf("wall output = %q", out)
	}
}

func TestOverviewCommand(t *testing.T) {
	out := runCLI(t, "overview")
	if !strings.Contains(out, "片区 3 个") || !strings.Contains(out, "实景建筑 12 栋") {
		t.Fatalf("overview output = %q", out)
	}
	if !strings.Contains(out, "规划 145000 ㎡ / 272 栋") {
		t.Fatalf("overview output = %q", out)
	}
	if !strings.Contains(out, "已达成里程碑: 1.00亿 / 3.00亿 / 5.00亿") {
		t.Fatalf("overview output = %q", out)
	}
}

func TestExportCommand(t *testing.T) {
	dir := t.TempDir()

	path := filepath.Join(dir, "mideast.csv")
	out := runCLI(t, "export", "-kind", "structures", "-target", "Z-MIDEAST", "-out", path)
	if !strings.Contains(out, "written") {
		t.Fatalf("export output = %q", out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if !strings.HasPrefix(string(raw), "id,zone_id,name") {
		t.Fatalf("file content = %q", string(raw))
	}

	sheet := filepath.Join(dir, "SD-0001.csv")
	runCLI(t, "export", "-kind", "callsheet", "-target", "SD-0001", "-out", sheet)
	if _, err := os.Stat(sheet); err != nil {
		t.Fatalf("the call sheet was not written: %v", err)
	}

	var buf bytes.Buffer
	if err := run([]string{"export", "-kind", "structures", "-target", "Z-MIDEAST"}, &buf); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("export without -out: err = %v, want invalid", err)
	}
	if err := run([]string{"export", "-kind", "blueprint", "-target", "Z-MIDEAST", "-out", path}, &buf); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("unknown kind: err = %v, want invalid", err)
	}
}

// TestExportOfABlockedCallSheetLeavesNoArtefact checks the command line side of
// the call sheet export: a day that shoots on an unfinished set has to fail and
// must not leave a half written file behind.
func TestExportOfABlockedCallSheetLeavesNoArtefact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "SD-0002.csv")

	var buf bytes.Buffer
	err := run([]string{"export", "-kind", "callsheet", "-target", "SD-0002", "-out", path}, &buf)
	if err == nil {
		t.Fatalf("export: want an error, got nil; output = %q", buf.String())
	}
	if !errors.Is(err, errs.ErrNotReady) {
		t.Fatalf("export: err = %v, want a prerequisite error", err)
	}
	if got := exitCode(err); got != 4 {
		t.Fatalf("exit code = %d, want 4", got)
	}
	if _, statErr := os.Stat(path); statErr == nil {
		raw, _ := os.ReadFile(path)
		t.Fatalf("a failed call sheet export must not leave an artefact behind, content = %q", string(raw))
	}
}

func TestExitCodeMapping(t *testing.T) {
	if got := exitCode(nil); got != 0 {
		t.Fatalf("exit code for nil = %d, want 0", got)
	}
	if got := exitCode(errors.New("boom")); got != 1 {
		t.Fatalf("exit code for a plain error = %d, want 1", got)
	}
	if got := exitCode(errs.ErrNotReady); got != 4 {
		t.Fatalf("exit code for a prerequisite error = %d, want 4", got)
	}
}
