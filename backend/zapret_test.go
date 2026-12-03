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
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(listsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(utilsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	winws := filepath.Join(binDir, "winws.exe")
	if err := os.WriteFile(winws, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(tmp, "service.bat"), []byte("@echo off\r\nset \"LOCAL_VERSION=1.10.4\"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	batContent := strings.Join([]string{
		`@echo off`,
		`chcp 65001 > nul`,
		`cd /d "%~dp0"`,
		`call service.bat status_zapret`,
		`call service.bat check_updates`,
		`call service.bat load_game_filter`,
		`call service.bat load_user_lists`,
		`set "BIN=%~dp0bin\"`,
		`set "LISTS=%~dp0lists\"`,
		`start "zapret: %~n0" /min "%BIN%winws.exe" --wf-tcp=80,443,2053,%GameFilterTCP% --wf-udp=443,50000-50100,%GameFilterUDP% ^`,
		`--filter-udp=443 --hostlist="%LISTS%list-general.txt" --hostlist="%LISTS%list-general-user.txt" --dpi-desync=fake --new ^`,
		`--filter-tcp=%GameFilterTCP% --ipset="%LISTS%ipset-all.txt" --dpi-desync=multisplit`,
	}, "\r\n")

	if err := os.WriteFile(filepath.Join(tmp, "general (ALT).bat"), []byte(batContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "general.bat"), []byte(batContent), 0o644); err != nil {
		t.Fatal(err)
	}

	info := DiscoverZapret(tmp, "")
	if !info.Found {
		t.Fatalf("expected zapret to be found, got %+v", info)
	}
	if info.InstalledVersion != "1.10.4" {
		t.Fatalf("expected InstalledVersion 1.10.4 from service.bat, got %q", info.InstalledVersion)
	}
	if info.RecommendedVersion != RecommendedZapretVersion {
		t.Fatalf("expected RecommendedVersion %q, got %q", RecommendedZapretVersion, info.RecommendedVersion)
	}

	if err := os.WriteFile(filepath.Join(tmp, "zapret.version"), []byte("\uFEFF1.9.7b\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	infoWithVerFile := DiscoverZapret(tmp, "")
	if infoWithVerFile.InstalledVersion != "1.9.7b" {
		t.Fatalf("expected InstalledVersion 1.9.7b from zapret.version, got %q", infoWithVerFile.InstalledVersion)
	}

	exe, args, err := ParseZapretBat(tmp, info.Selected)
	if err != nil {
		t.Fatalf("ParseZapretBat failed: %v", err)
	}
	if exe != winws {
		t.Fatalf("expected exe %q, got %q", winws, exe)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--wf-tcp=80,443,2053,12") || !strings.Contains(joined, "--wf-udp=443,50000-50100,12") {
		t.Fatalf("expected GameFilterTCP/UDP=12 in args, got: %s", joined)
	}
	if !fileExists(filepath.Join(listsDir, "list-general-user.txt")) {
		t.Fatalf("expected ensureZapretUserLists to create list-general-user.txt")
	}

	if err := os.WriteFile(filepath.Join(utilsDir, "game_filter.enabled"), []byte("mode=tcp\r\ntcp=1024-65535\r\nudp=1024-65535\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, argsTCP, err := ParseZapretBat(tmp, info.Selected)
	if err != nil {
		t.Fatal(err)
	}
	joinedTCP := strings.Join(argsTCP, " ")
	if !strings.Contains(joinedTCP, "--wf-tcp=80,443,2053,1024-65535") || !strings.Contains(joinedTCP, "--wf-udp=443,50000-50100,12") {
		t.Fatalf("expected GameFilterTCP=1024-65535 and GameFilterUDP=12, got: %s", joinedTCP)
	}
}

func TestBuildZapretProxyRawFilter(t *testing.T) {
	raw := BuildZapretProxyRawFilter("80,443,2053", "443,50000-50100", 16, 45000, 45999)
	if !strings.Contains(raw, "ifIdx == 16 and ") {
		t.Fatalf("expected physical interface filter ifIdx == 16, got: %s", raw)
	}
	if !strings.Contains(raw, "tcp.SrcPort >= 45000 and tcp.SrcPort <= 45999") {
		t.Fatalf("expected outbound TCP proxy port filter, got: %s", raw)
	}
	if !strings.Contains(raw, "udp.SrcPort >= 45000 and udp.SrcPort <= 45999") {
		t.Fatalf("expected outbound UDP proxy port filter, got: %s", raw)
	}
	if !strings.Contains(raw, "tcp.DstPort >= 45000 and tcp.DstPort <= 45999") {
		t.Fatalf("expected inbound TCP proxy port filter, got: %s", raw)
	}
	if !strings.Contains(raw, "ip.DstAddr < 198.18.0.0 or ip.DstAddr > 198.19.255.255") {
		t.Fatalf("expected mihomo Fake-IP 198.18.0.0/15 exclusion, got: %s", raw)
	}

	origArgs := []string{"--wf-tcp=80,443", "--wf-udp=443", "--dpi-desync=fake"}
	scoped := applyZapretRuntimeFilter(origArgs, 16, true)
	if len(scoped) != 2 || !strings.HasPrefix(scoped[0], "--wf-raw=") || scoped[1] != "--dpi-desync=fake" {
		t.Fatalf("unexpected scoped args: %v", scoped)
	}

	globalArgs := applyZapretRuntimeFilter(origArgs, 16, false)
	if len(globalArgs) != 4 || globalArgs[0] != "--wf-iface=16" {
		t.Fatalf("expected --wf-iface=16 prepended in global mode, got: %v", globalArgs)
	}
}

func TestUpdateZapretDirPreservesPS1AndWritesVersionFile(t *testing.T) {
	parent := t.TempDir()
	zapretDir := filepath.Join(parent, "zapret")
	if err := os.MkdirAll(filepath.Join(zapretDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(zapretDir, "lists"), 0o755); err != nil {
		t.Fatal(err)
	}

	ps1Path := filepath.Join(zapretDir, "update.ps1")
	if err := os.WriteFile(ps1Path, []byte("# user updater script"), 0o644); err != nil {
		t.Fatal(err)
	}
	userListPath := filepath.Join(zapretDir, "lists", "list-general-user.txt")
	if err := os.WriteFile(userListPath, []byte("mycustom.domain.org\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapretDir, "zapret.version"), []byte("1.10.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapretDir, "old_file.bat"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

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
	addZipFile("bin/winws.exe", "new-winws-binary")
	addZipFile("general (ALT).bat", `@echo off`+"\r\n"+`"%~dp0bin\winws.exe" --wf-tcp=80,443`)
	addZipFile("service.bat", `@echo off`+"\r\n"+`set "LOCAL_VERSION=1.10.4"`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	zipBytes := zipBuf.Bytes()
	sum := sha256.Sum256(zipBytes)
	digest := "sha256:" + hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release" {
			rel := zapretGitHubRelease{
				TagName: "v1.10.4",
				Assets: []zapretGitHubAsset{
					{
						Name:               "zapret-discord-youtube-1.10.4.zip",
						BrowserDownloadURL: srv.URL + "/download.zip",
						Digest:             digest,
					},
				},
			}
			_ = json.NewEncoder(w).Encode(rel)
			return
		}
		if r.URL.Path == "/download.zip" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(zipBytes)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	origURL := zapretReleaseAPIURL
	zapretReleaseAPIURL = srv.URL + "/release"
	defer func() { zapretReleaseAPIURL = origURL }()

	chk := CheckZapretUpdate(zapretDir, "")
	if !chk.UpdateAvailable || chk.LatestVersion != "1.10.4" || chk.InstalledVersion != "1.10.3" {
		t.Fatalf("unexpected CheckZapretUpdate result: %+v", chk)
	}

	updated, err := UpdateZapretDir(zapretDir, "", "1.10.4", nil)
	if err != nil {
		t.Fatalf("UpdateZapretDir failed: %v", err)
	}
	if updated.InstalledVersion != "1.10.4" || updated.UpdateAvailable {
		t.Fatalf("expected InstalledVersion=1.10.4 and UpdateAvailable=false, got: %+v", updated)
	}
	if !fileExists(ps1Path) {
		t.Fatalf("expected update.ps1 to be preserved")
	}
	userListRaw, err := os.ReadFile(userListPath)
	if err != nil || !strings.Contains(string(userListRaw), "mycustom.domain.org") {
		t.Fatalf("expected list-general-user.txt to be preserved, got: %q (%v)", string(userListRaw), err)
	}
	if fileExists(filepath.Join(zapretDir, "old_file.bat")) {
		t.Fatalf("expected old_file.bat to be moved to zapret_backup")
	}
	if !fileExists(filepath.Join(parent, "zapret_backup", "old_file.bat")) {
		t.Fatalf("expected old_file.bat in zapret_backup")
	}
}
