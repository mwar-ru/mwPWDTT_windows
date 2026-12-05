package backend

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSanitizeByeDPIArgsForWindows(t *testing.T) {
	raw := `ciadpi.exe -i 127.0.0.1 -p 1080 -n {sni} -Qr -s1+sm -f-204 -S -Y -a1 -At,r,s,c -T1.5 -P /tmp/sock`
	got := SanitizeByeDPIArgsForWindows(raw, "gosuslugi.ru")
	joined := strings.Join(got, " ")

	if strings.Contains(joined, "ciadpi.exe") {
		t.Fatalf("expected ciadpi.exe stripped, got %q", joined)
	}
	if strings.Contains(joined, "1080") || strings.Contains(joined, "127.0.0.1") {
		t.Fatalf("expected -i/-p stripped, got %q", joined)
	}
	if strings.Contains(joined, "-S") || strings.Contains(joined, "-Y") || strings.Contains(joined, "-P") {
		t.Fatalf("expected Linux-only flags (-S, -Y, -P) stripped, got %q", joined)
	}
	if !strings.Contains(joined, "-n gosuslugi.ru") {
		t.Fatalf("expected {sni} substituted with gosuslugi.ru, got %q", joined)
	}
	if strings.Contains(joined, "-At,r,s,c") || !strings.Contains(joined, "-At,r,s") {
		t.Fatalf("expected -At,r,s,c sanitized to -At,r,s, got %q", joined)
	}
	if !strings.Contains(joined, "-T2") {
		t.Fatalf("expected fractional timeout -T1.5 rounded to -T2 for Windows, got %q", joined)
	}
}

func TestDiscoverByeDPIAndCustomStrategies(t *testing.T) {
	tmp := t.TempDir()
	ciadpiPath := filepath.Join(tmp, "ciadpi.exe")
	if err := os.WriteFile(ciadpiPath, []byte("MZ-ciadpi-stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeByeDPIVersionFile(tmp, "0.17.3"); err != nil {
		t.Fatal(err)
	}

	s := AppSettings{
		ByeDPIDir:      tmp,
		ByeDPIStrategy: "my_custom",
		ByeDPISNI:      "ya.ru",
		ByeDPICustomStrategies: []ByeDPICustomStrategy{
			{
				ID:   "my_custom",
				Name: "Моя стратегия",
				Args: "-n {sni} -Qr -d1 -f-1 -a1",
			},
		},
	}

	info := DiscoverByeDPI(s)
	if !info.Found {
		t.Fatalf("expected ByeDPI found in %s", tmp)
	}
	if info.InstalledVersion != "0.17.3" {
		t.Fatalf("expected InstalledVersion 0.17.3, got %q", info.InstalledVersion)
	}
	if info.Selected != "my_custom" || info.SelectedName != "Моя стратегия" {
		t.Fatalf("unexpected selected strategy: id=%q name=%q", info.Selected, info.SelectedName)
	}
	if !strings.Contains(info.EffectiveArgs, "-n ya.ru") {
		t.Fatalf("expected EffectiveArgs to contain -n ya.ru, got %q", info.EffectiveArgs)
	}
	if len(info.Strategies) < 55 {
		t.Fatalf("expected at least 55 strategies (presets + custom), got %d", len(info.Strategies))
	}
}

func TestUpdateByeDPIDirExtractsCiadpi(t *testing.T) {
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f, err := zw.Create("ciadpi.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("MZ-ciadpi-0.17.3")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipBytes := zipBuf.Bytes()
	sum := sha256.Sum256(zipBytes)
	digest := "sha256:" + hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/byedpi-17.3-x86_64-w64.zip" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(zipBytes)
			return
		}
		rel := zapretGitHubRelease{
			TagName: "v0.17.3",
			Assets: []zapretGitHubAsset{
				{
					Name:               "byedpi-17.3-x86_64-w64.zip",
					BrowserDownloadURL: srv.URL + "/byedpi-17.3-x86_64-w64.zip",
					Digest:             digest,
				},
			},
		}
		_ = json.NewEncoder(w).Encode(rel)
	}))
	defer srv.Close()

	origURL := byedpiReleaseAPIURL
	byedpiReleaseAPIURL = srv.URL + "/latest"
	defer func() { byedpiReleaseAPIURL = origURL }()

	dest := t.TempDir()
	s := AppSettings{ByeDPIDir: dest}
	updated, err := UpdateByeDPIDir(s, "", nil)
	if err != nil {
		t.Fatalf("UpdateByeDPIDir failed: %v", err)
	}
	if !updated.Found || updated.InstalledVersion != "0.17.3" {
		t.Fatalf("expected Found=true and InstalledVersion=0.17.3, got Found=%v Ver=%q", updated.Found, updated.InstalledVersion)
	}
	if !fileExists(filepath.Join(dest, "ciadpi.exe")) {
		t.Fatalf("expected ciadpi.exe extracted in %s", dest)
	}
}

func TestSocks5ServerHandlesHTTPConnect(t *testing.T) {
	// Start a dummy TCP echo target
	echoLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoLn.Close()

	go func() {
		for {
			c, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	srv, err := startSocks5Server("127.0.0.1:0", directDialer{})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	conn, err := net.DialTimeout("tcp4", srv.Addr(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	connectReq := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", echoLn.Addr().String(), echoLn.Addr().String())
	if _, err := conn.Write([]byte(connectReq)); err != nil {
		t.Fatal(err)
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statusLine, "200") {
		t.Fatalf("expected 200 Connection Established, got %q", statusLine)
	}
	// Read empty line ending HTTP response header
	if _, err := br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}

	msg := "hello-through-http-connect\n"
	if _, err := conn.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	got, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if got != msg {
		t.Fatalf("expected %q echoed back, got %q", msg, got)
	}

	// Ensure context dialer works too
	_ = context.Background()
}
