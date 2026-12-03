package backend

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverZapretAndParseFlowsealBat(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	listsDir := filepath.Join(tmp, "lists")
	utilsDir := filepath.Join(tmp, "utils")
	for _, d := range []string{binDir, listsDir, utilsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	winws := filepath.Join(binDir, "winws.exe")
	if err := os.WriteFile(winws, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Modern v1.10.4 flowseal/zapret-discord-youtube bat with %GameFilterTCP%, %GameFilterUDP%, and *-user.txt lists
	batContent := "@echo off\r\n" +
		"chcp 65001 > nul\r\n" +
		"cd /d \"%~dp0\"\r\n" +
		"call service.bat status_zapret\r\n" +
		"call service.bat load_game_filter\r\n" +
		"call service.bat load_user_lists\r\n" +
		"set \"BIN=%~dp0bin\\\"\r\n" +
		"set \"LISTS=%~dp0lists\\\"\r\n" +
		"cd /d %BIN%\r\n" +
		"start \"zapret: %~n0\" /min \"%BIN%winws.exe\" --wf-tcp=80,443,2053,%GameFilterTCP% --wf-udp=443,50000-50100,%GameFilterUDP% ^\r\n" +
		"--filter-udp=443 --hostlist=\"%LISTS%list-general.txt\" --hostlist=\"%LISTS%list-general-user.txt\" --dpi-desync=fake --new ^\r\n" +
		"--filter-tcp=%GameFilterTCP% --filter-udp=%GameFilterUDP% --dpi-desync=fake,split2\r\n"

	if err := os.WriteFile(filepath.Join(tmp, "general (ALT).bat"), []byte(batContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "general (ALT2).bat"), []byte(batContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "service.bat"), []byte("@echo off\r\nset \"LOCAL_VERSION=1.10.3\"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	info := DiscoverZapret(tmp, "general (ALT2).bat")
	if !info.Found {
		t.Fatalf("expected DiscoverZapret to find zapret in %s", tmp)
	}
	if info.InstalledVersion != "1.10.3" {
		t.Fatalf("expected InstalledVersion=1.10.3 from service.bat fallback, got %q", info.InstalledVersion)
	}
	if info.RecommendedVersion != RecommendedZapretVersion {
		t.Fatalf("expected RecommendedVersion=%s, got %q", RecommendedZapretVersion, info.RecommendedVersion)
	}
	if len(info.Strategies) != 2 {
		t.Fatalf("expected 2 strategies (excluding service.bat), got %v", info.Strategies)
	}
	if info.Selected != "general (ALT2).bat" {
		t.Fatalf("expected Selected=general (ALT2).bat, got %s", info.Selected)
	}

	// Verify UTF-8 BOM zapret.version takes precedence over service.bat
	if err := os.WriteFile(filepath.Join(tmp, "zapret.version"), []byte("\xef\xbb\xbf1.10.4\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	infoWithVerFile := DiscoverZapret(tmp, "")
	if infoWithVerFile.InstalledVersion != "1.10.4" {
		t.Fatalf("expected InstalledVersion=1.10.4 from zapret.version, got %q", infoWithVerFile.InstalledVersion)
	}

	// Default disabled game filter -> 12
	exe, args, err := ParseZapretBat(tmp, "general (ALT).bat")
	if err != nil {
		t.Fatalf("ParseZapretBat error: %v", err)
	}
	if exe != winws {
		t.Fatalf("expected exe=%s, got %s", winws, exe)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--wf-tcp=80,443,2053,12") || !strings.Contains(joined, "--wf-udp=443,50000-50100,12") {
		t.Fatalf("expected GameFilterTCP/UDP=12 in args, got: %s", joined)
	}
	if strings.Contains(joined, "%") {
		t.Fatalf("expected no unexpanded %% variables in args, got: %s", joined)
	}
	if !fileExists(filepath.Join(listsDir, "list-general-user.txt")) {
		t.Fatalf("expected ensureZapretUserLists to create list-general-user.txt")
	}

	// Test v1.10.4 key=value game_filter.enabled (mode=all, tcp=1024-65535, udp=2000-60000)
	gfContent := "mode=all\r\ntcp=1024-65535\r\nudp=2000-60000\r\n"
	if err := os.WriteFile(filepath.Join(utilsDir, "game_filter.enabled"), []byte(gfContent), 0o644); err != nil {
		t.Fatal(err)
	}
	_, args2, err := ParseZapretBat(tmp, "general (ALT).bat")
	if err != nil {
		t.Fatalf("ParseZapretBat with v1.10.4 game_filter.enabled error: %v", err)
	}
	joined2 := strings.Join(args2, " ")
	if !strings.Contains(joined2, "--wf-tcp=80,443,2053,1024-65535") || !strings.Contains(joined2, "--wf-udp=443,50000-50100,2000-60000") {
		t.Fatalf("expected custom TCP/UDP ranges in args, got: %s", joined2)
	}
}

func TestUpdateZapretDirPreservesPS1AndWritesVersionFile(t *testing.T) {
	parentDir := t.TempDir()
	zapDir := filepath.Join(parentDir, "zapret")
	if err := os.MkdirAll(filepath.Join(zapDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(zapDir, "lists"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Existing files: user's updater.ps1, old zapret.version, custom list-general-user.txt, and old general (ALT).bat
	ps1Path := filepath.Join(zapDir, "update_zapret.ps1")
	ps1Content := "# User custom PowerShell updater script\r\nWrite-Host 'Hello'\r\n"
	if err := os.WriteFile(ps1Path, []byte(ps1Content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapDir, "zapret.version"), []byte("1.10.2\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapDir, "general (ALT).bat"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapDir, "bin", "winws.exe"), []byte("old-bin"), 0o644); err != nil {
		t.Fatal(err)
	}
	customUserList := "mycustomdomain.org\r\n"
	if err := os.WriteFile(filepath.Join(zapDir, "lists", "list-general-user.txt"), []byte(customUserList), 0o644); err != nil {
		t.Fatal(err)
	}

	// Build a zip archive in memory simulating zapret-discord-youtube-1.10.4.zip
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	addZipFile := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	addZipFile("general (ALT).bat", "@echo off\r\n\"%BIN%winws.exe\" --wf-tcp=80,443\r\n")
	addZipFile("general (ALT2).bat", "@echo off\r\n\"%BIN%winws.exe\" --wf-tcp=80,443\r\n")
	addZipFile("service.bat", "@echo off\r\nset \"LOCAL_VERSION=1.10.4\"\r\n")
	addZipFile("bin/winws.exe", "new-winws-1.10.4")
	addZipFile("lists/list-general.txt", "discord.com\r\n")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipBytes := zipBuf.Bytes()
	sum := sha256.Sum256(zipBytes)
	digest := "sha256:" + hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release" {
			rel := githubLatestRelease{
				TagName: "1.10.4",
				Assets: []githubReleaseAsset{
					{
						Name:               "zapret-discord-youtube-1.10.4.zip",
						BrowserDownloadURL: srv.URL + "/download.zip",
						Digest:             digest,
						Size:               int64(len(zipBytes)),
					},
				},
			}
			_ = json.NewEncoder(w).Encode(rel)
			return
		}
		if r.URL.Path == "/download.zip" {
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	updated, err := UpdateZapretDir(zapDir, "general (ALT).bat", srv.URL+"/release", nil)
	if err != nil {
		t.Fatalf("UpdateZapretDir failed: %v", err)
	}
	if updated.InstalledVersion != "1.10.4" {
		t.Fatalf("expected InstalledVersion=1.10.4 after update, got %q", updated.InstalledVersion)
	}
	if updated.UpdateAvailable {
		t.Fatalf("expected UpdateAvailable=false after update")
	}

	// Verify user's .ps1 script was NOT touched
	gotPS1, err := os.ReadFile(ps1Path)
	if err != nil || string(gotPS1) != ps1Content {
		t.Fatalf("expected update_zapret.ps1 to be preserved intact, err=%v", err)
	}
	// Verify zapret.version was updated to 1.10.4
	gotVer, err := os.ReadFile(filepath.Join(zapDir, "zapret.version"))
	if err != nil || strings.TrimSpace(string(gotVer)) != "1.10.4" {
		t.Fatalf("expected zapret.version=1.10.4, got %q (err=%v)", string(gotVer), err)
	}
	// Verify user's custom list-general-user.txt was preserved from backup
	gotUserList, err := os.ReadFile(filepath.Join(zapDir, "lists", "list-general-user.txt"))
	if err != nil || string(gotUserList) != customUserList {
		t.Fatalf("expected custom list-general-user.txt to be preserved, got %q", string(gotUserList))
	}
	// Verify ../zapret_backup was created
	if st, err := os.Stat(filepath.Join(parentDir, "zapret_backup")); err != nil || !st.IsDir() {
		t.Fatalf("expected zapret_backup folder to be created in parent dir")
	}
}
