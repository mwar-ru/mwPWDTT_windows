package backend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverZapretAndParseFlowsealBat(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	listsDir := filepath.Join(tmp, "lists")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(listsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	winwsPath := filepath.Join(binDir, "winws.exe")
	if err := os.WriteFile(winwsPath, []byte("MZ-dummy"), 0o755); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(filepath.Join(tmp, "service.bat"), []byte("@echo off\r\n"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "cloudflare_switch.bat"), []byte("@echo off\r\n"), 0o644)

	altBat := `@echo off
chcp 65001 > nul
cd /d "%~dp0"
call service.bat status_zapret
set "BIN=%~dp0bin\"
set "LISTS=%~dp0lists\"

start "zapret: general (ALT)" /min "%BIN%winws.exe" --wf-tcp=80,443,%GameFilter% ^
--wf-udp=443,50000-50100,%GameFilter% ^
--filter-udp=443 --hostlist="%LISTS%list-general.txt" --dpi-desync=fake --dpi-desync-repeats=6 --new ^
--filter-tcp=80,443 --hostlist="%LISTS%list-general.txt" --dpi-desync=fake,split2
`
	if err := os.WriteFile(filepath.Join(tmp, "general (ALT).bat"), []byte(altBat), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "general (ALT2).bat"), []byte(altBat), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "general.bat"), []byte(altBat), 0o644); err != nil {
		t.Fatal(err)
	}

	info := DiscoverZapret(tmp, "general (ALT2).bat")
	if !info.Found {
		t.Fatalf("expected DiscoverZapret Found=true, got %+v", info)
	}
	if len(info.Strategies) != 3 {
		t.Fatalf("expected 3 strategy .bat files (excluding service/cloudflare_switch), got %v", info.Strategies)
	}
	if info.Strategies[0] != "general.bat" {
		t.Fatalf("expected general.bat sorted first, got %v", info.Strategies)
	}
	if info.Selected != "general (ALT2).bat" {
		t.Fatalf("expected Selected='general (ALT2).bat', got %q", info.Selected)
	}

	exe, args, err := ParseZapretBat(tmp, "general (ALT).bat")
	if err != nil {
		t.Fatalf("ParseZapretBat error: %v", err)
	}
	if !strings.EqualFold(exe, winwsPath) {
		t.Fatalf("expected exe=%q, got %q", winwsPath, exe)
	}
	if len(args) == 0 || args[0] != "--wf-tcp=80,443,12" {
		t.Fatalf("unexpected parsed args[0]: %v", args)
	}
	wantHostlist := "--hostlist=" + filepath.Join(listsDir, "list-general.txt")
	foundHostlist := false
	for _, a := range args {
		if strings.EqualFold(a, wantHostlist) {
			foundHostlist = true
			break
		}
	}
	if !foundHostlist {
		t.Fatalf("expected expanded hostlist arg %q in %v", wantHostlist, args)
	}
}
