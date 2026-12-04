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

func TestParseZapretBatAndGameFilter(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	listsDir := filepath.Join(tmp, "lists")
	utilsDir := filepath.Join(tmp, "utils")
	for _, d := range []string{binDir, listsDir, utilsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	winwsPath := filepath.Join(binDir, "winws.exe")
	if err := os.WriteFile(winwsPath, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}

	batContent := strings.Join([]string{
		"@echo off",
		`set "BIN=%~dp0bin\"`,
		`set "LISTS=%~dp0lists\"`,
		`call service.bat status_zapret`,
		`call service.bat check_updates`,
		`call service.bat load_game_filter`,
		`call service.bat load_user_lists`,
		`start "zapret: %~n0" /min "%BIN%winws.exe" --wf-tcp=80,443,%GameFilterTCP% --wf-udp=443,%GameFilterUDP% ^`,
		`--filter-udp=443 --hostlist="%LISTS%list-general.txt" --hostlist-exclude="%LISTS%list-exclude-user.txt" --new ^`,
		`--filter-tcp=80,443,%GameFilter% --ipset="%LISTS%ipset-all.txt"`,
	}, "\r\n")

	batFile := filepath.Join(tmp, "general (ALT).bat")
	if err := os.WriteFile(batFile, []byte(batContent), 0o644); err != nil {
		t.Fatal(err)
	}

	exe, args, err := ParseZapretBat(tmp, "general (ALT).bat")
	if err != nil {
		t.Fatalf("ParseZapretBat default failed: %v", err)
	}
	if exe != winwsPath {
		t.Fatalf("expected exe %s, got %s", winwsPath, exe)
	}

	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--wf-tcp=80,443,12") || !strings.Contains(joined, "--wf-udp=443,12") {
		t.Fatalf("expected disabled game filter ports (12), got args: %v", args)
	}

	for _, uFile := range []string{"ipset-exclude-user.txt", "list-general-user.txt", "list-exclude-user.txt"} {
		if !fileExists(filepath.Join(listsDir, uFile)) {
			t.Fatalf("expected user list %s to be auto-created", uFile)
		}
	}

	if err := os.WriteFile(filepath.Join(utilsDir, "game_filter.enabled"), []byte("tcp\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, argsTCP, err := ParseZapretBat(tmp, "general (ALT).bat")
	if err != nil {
		t.Fatalf("ParseZapretBat tcp mode failed: %v", err)
	}
	joinedTCP := strings.Join(argsTCP, " ")
	if !strings.Contains(joinedTCP, "--wf-tcp=80,443,1024-65535") || !strings.Contains(joinedTCP, "--wf-udp=443,12") {
		t.Fatalf("expected tcp=1024-65535 and udp=12, got args: %v", argsTCP)
	}
}

func TestParseZapret200BatWithBlankContinuationsAndYoutubeWS(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	listsDir := filepath.Join(tmp, "lists")
	luaDir := filepath.Join(tmp, "lua")
	utilsDir := filepath.Join(tmp, "utils")
	svcDir := filepath.Join(tmp, ".service")
	for _, d := range []string{binDir, listsDir, luaDir, utilsDir, svcDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	winws2Path := filepath.Join(binDir, "winws2.exe")
	if err := os.WriteFile(winws2Path, []byte("stub2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svcDir, "version.txt"), []byte("2.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	bat200 := strings.Join([]string{
		"@echo off",
		"chcp 65001 > nul",
		`set "BIN=%~dp0bin\"`,
		`set "LISTS=%~dp0lists\"`,
		`set "LUA=%~dp0lua\"`,
		`cd /d "%BIN%"`,
		`call "%~dp0service.bat" status_zapret`,
		`call "%~dp0service.bat" load_game_filter`,
		`call "%~dp0service.bat" load_youtube_ws`,
		`call "%~dp0service.bat" load_user_lists`,
		`start "zapret: %~n0" /min "%BIN%winws2.exe" --wf-tcp-out=80,443,2053,%GameFilterTCP% --wf-udp-out=443,50000-50100,%GameFilterUDP% %YoutubeWSOptions% ^`,
		"",
		`--lua-init=@"%LUA%blobs.lua" ^`,
		"",
		`%YoutubeWSProfile% ^`,
		"",
		`--filter-tcp=80,443 --hostlist="%LISTS%list-general.txt" --lua-desync=multidisorder:pos=1,midsld`,
	}, "\r\n")

	if err := os.WriteFile(filepath.Join(tmp, "general (ALT).bat"), []byte(bat200), 0o644); err != nil {
		t.Fatal(err)
	}

	info := DiscoverZapret(tmp, "general (ALT).bat")
	if !info.Found || info.WinwsPath != winws2Path {
		t.Fatalf("expected DiscoverZapret to find winws2.exe, got %+v", info)
	}
	if info.InstalledVersion != "2.0.0" {
		t.Fatalf("expected version 2.0.0 from .service/version.txt, got %q", info.InstalledVersion)
	}

	exe, args, err := ParseZapretBat(tmp, "general (ALT).bat")
	if err != nil {
		t.Fatalf("ParseZapretBat 2.0.0 failed: %v", err)
	}
	if exe != winws2Path {
		t.Fatalf("expected exe %s, got %s", winws2Path, exe)
	}

	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--wf-tcp-out=80,443,2053,12") {
		t.Fatalf("expected --wf-tcp-out in args, got: %s", joined)
	}
	if !strings.Contains(joined, "blobs.lua") {
		t.Fatalf("expected lua blobs.lua after blank-line ^ continuation, got: %s", joined)
	}
	if !strings.Contains(joined, "--name=GooglevideoWS") {
		t.Fatalf("expected YoutubeWSProfile in args, got: %s", joined)
	}
	if !strings.Contains(joined, "--lua-desync=multidisorder:pos=1,midsld") {
		t.Fatalf("expected trailing profile after blank-line ^ continuations, got: %s", joined)
	}

	proxyArgs := applyZapretRuntimeFilter(args, 11, true)
	proxyJoined := strings.Join(proxyArgs, " ")
	if strings.Contains(proxyJoined, "--wf-tcp-out=") || strings.Contains(proxyJoined, "--wf-udp-out=") || strings.Contains(proxyJoined, "--wf-tcp-empty=") {
		t.Fatalf("expected --wf-tcp-out/--wf-udp-out/--wf-tcp-empty to be replaced by --wf-raw in proxy mode, got: %s", proxyJoined)
	}
	if !strings.Contains(proxyJoined, "tcp.DstPort == 2053") {
		t.Fatalf("expected ports from --wf-tcp-out to be compiled into --wf-raw, got: %s", proxyJoined)
	}
}

func TestBuildZapretProxyRawFilter(t *testing.T) {
	joined := strings.Join(applyZapretRuntimeFilter([]string{
		"--wf-tcp=80,443,2053,1024-65535",
		"--wf-udp=443,50000-50100",
		"--filter-tcp=80,443",
	}, 14, true), " ")

	if strings.Contains(joined, "--wf-tcp=") || strings.Contains(joined, "--wf-udp=") {
		t.Fatalf("expected --wf-tcp/--wf-udp to be replaced by --wf-raw in proxy mode, got: %s", joined)
	}
	if !strings.Contains(joined, "--wf-raw=!impostor and !loopback and ifIdx == 14") {
		t.Fatalf("expected physical interface binding ifIdx == 14 in --wf-raw, got: %s", joined)
	}
	if !strings.Contains(joined, "tcp.SrcPort >= 45000 and tcp.SrcPort <= 45999") {
		t.Fatalf("expected proxy source port range 45000..45999 in --wf-raw, got: %s", joined)
	}
	if !strings.Contains(joined, "ip.DstAddr < 198.18.0.0 or ip.DstAddr > 198.19.255.255") {
		t.Fatalf("expected mihomo Fake-IP 198.18.0.0/15 exclusion in --wf-raw, got: %s", joined)
	}

	directJoined := strings.Join(applyZapretRuntimeFilter([]string{
		"--wf-tcp=80,443",
	}, 14, false), " ")
	if !strings.Contains(directJoined, "--wf-iface=14 --wf-tcp=80,443") {
		t.Fatalf("expected --wf-iface=14 in direct mode, got: %s", directJoined)
	}
}

func TestZapretVersionAndUpdate(t *testing.T) {
	tmp := t.TempDir()
	zapDir := filepath.Join(tmp, "zapret")
	if err := os.MkdirAll(filepath.Join(zapDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(zapDir, "lists"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapDir, "bin", "winws.exe"), []byte("old-winws"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapDir, "general.bat"), []byte("@echo off\r\n\"%BIN%winws.exe\" --wf-tcp=80,443\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapDir, "service.bat"), []byte("@echo off\r\nset \"LOCAL_VERSION=1.10.4\"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapDir, "update.ps1"), []byte("# user updater script"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zapDir, "lists", "list-general-user.txt"), []byte("mycustom.domain\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	info := DiscoverZapret(zapDir, "")
	if info.InstalledVersion != "1.10.4" {
		t.Fatalf("expected fallback version 1.10.4 from service.bat, got %q", info.InstalledVersion)
	}
	if info.RecommendedVersion != "2.0.0" {
		t.Fatalf("expected recommended version 2.0.0, got %q", info.RecommendedVersion)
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
	addZipFile("bin/winws2.exe", "new-winws2-2.0.0")
	addZipFile("general (ALT).bat", "@echo off\r\n\"%BIN%winws2.exe\" --wf-tcp-out=80,443\r\n")
	addZipFile("service.bat", "@echo off\r\nset \"LOCAL_VERSION=2.0.0\"\r\n")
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
				TagName: "2.0.0",
				Assets: []zapretGitHubAsset{
					{
						Name:               "zapret-discord-youtube-2.0.0.zip",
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

	oldURL := zapretReleaseAPIURL
	zapretReleaseAPIURL = srv.URL + "/release"
	defer func() { zapretReleaseAPIURL = oldURL }()

	chk := CheckZapretUpdate(zapDir, "")
	if !chk.UpdateAvailable || chk.LatestVersion != "2.0.0" {
		t.Fatalf("expected update available to 2.0.0, got %+v", chk)
	}

	updated, err := UpdateZapretDir(zapDir, "", "", nil)
	if err != nil {
		t.Fatalf("UpdateZapretDir failed: %v", err)
	}
	if updated.InstalledVersion != "2.0.0" || updated.UpdateAvailable {
		t.Fatalf("expected installed 2.0.0 with no update available, got %+v", updated)
	}

	verBytes, err := os.ReadFile(filepath.Join(zapDir, "zapret.version"))
	if err != nil || strings.TrimSpace(string(verBytes)) != "2.0.0" {
		t.Fatalf("expected zapret.version to contain 2.0.0, got %q (err=%v)", string(verBytes), err)
	}
	if !fileExists(filepath.Join(zapDir, "update.ps1")) {
		t.Fatalf("expected user's update.ps1 script to be preserved")
	}
	userListBytes, err := os.ReadFile(filepath.Join(zapDir, "lists", "list-general-user.txt"))
	if err != nil || !strings.Contains(string(userListBytes), "mycustom.domain") {
		t.Fatalf("expected user list to be preserved, got %q", string(userListBytes))
	}
	if !fileExists(filepath.Join(tmp, "zapret_backup", "service.bat")) {
		t.Fatalf("expected backup in ../zapret_backup")
	}
}

func TestZapretTesterTargetsAndSummaries(t *testing.T) {
	tmp := t.TempDir()
	utilsDir := filepath.Join(tmp, "utils")
	if err := os.MkdirAll(utilsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetsContent := strings.Join([]string{
		"# comment",
		`DiscordMain = "https://discord.com"`,
		`CloudflareDNS1111 = "PING:1.1.1.1"`,
	}, "\r\n")
	if err := os.WriteFile(filepath.Join(utilsDir, "targets.txt"), []byte(targetsContent), 0o644); err != nil {
		t.Fatal(err)
	}

	targets := loadZapretTargets(tmp)
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets from targets.txt, got %d", len(targets))
	}
	if targets[0].Name != "DiscordMain" || targets[0].URL != "https://discord.com" || targets[0].PingTarget != "discord.com" {
		t.Fatalf("unexpected target[0]: %+v", targets[0])
	}
	if targets[1].Name != "CloudflareDNS1111" || targets[1].URL != "" || targets[1].PingTarget != "1.1.1.1" {
		t.Fatalf("unexpected target[1]: %+v", targets[1])
	}

	m := map[string]ZapretStrategySummary{
		"general (ALT).bat":   {Strategy: "general (ALT).bat", PassedChecks: 30, TotalChecks: 36, AvgPingMs: 40},
		"general (ALT11).bat": {Strategy: "general (ALT11).bat", PassedChecks: 36, TotalChecks: 36, AvgPingMs: 28},
	}
	recomputeBestStrategyLocked(m)
	if !m["general (ALT11).bat"].Best || m["general (ALT).bat"].Best {
		t.Fatalf("expected general (ALT11).bat to be marked Best, got %+v", m)
	}
}

func TestSortZapretStrategiesNaturalAlphabetical(t *testing.T) {
	input := []string{
		"general (SIMPLE FAKE ALT2).bat",
		"general (ALT10).bat",
		"general (FAKE TLS AUTO ALT).bat",
		"general (ALT2).bat",
		"general (SIMPLE FAKE).bat",
		"general.bat",
		"general (ALT).bat",
		"general (FAKE TLS AUTO).bat",
		"general (ALT13).bat",
		"general (SIMPLE FAKE ALT).bat",
		"general (FAKE TLS AUTO ALT2).bat",
	}
	sortZapretStrategies(input)
	want := []string{
		"general.bat",
		"general (ALT).bat",
		"general (ALT2).bat",
		"general (ALT10).bat",
		"general (ALT13).bat",
		"general (FAKE TLS AUTO).bat",
		"general (FAKE TLS AUTO ALT).bat",
		"general (FAKE TLS AUTO ALT2).bat",
		"general (SIMPLE FAKE).bat",
		"general (SIMPLE FAKE ALT).bat",
		"general (SIMPLE FAKE ALT2).bat",
	}
	for i := range want {
		if input[i] != want[i] {
			t.Fatalf("at index %d: got %q, want %q (full=%v)", i, input[i], want[i], input)
		}
	}
}
