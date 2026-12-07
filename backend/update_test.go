package backend

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.6.0-st.3", "1.6.0-st.2", true},
		{"1.6.0-st.2", "1.6.0-st.2", false},
		{"1.6.0-st.1", "1.6.0-st.2", false},
		{"1.6.0-st.2", "1.6.0", true},
		{"1.7.0-st.1", "1.6.0-st.9", true},
		{"1.5.9-st.9", "1.6.0-st.1", false},
		{"1.6.0-st.19", "1.6.0-st.18", true},
		{"1.6.0-st.18", "1.6.0-st.16", true},
	}
	for _, tc := range cases {
		if got := isNewer(tc.a, tc.b); got != tc.want {
			t.Errorf("isNewer(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckUpdateUsesWebRedirectPrimaryWithoutAPICall(t *testing.T) {
	var apiHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/latest":
			apiHits.Add(1)
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		case "/web/latest":
			w.Header().Set("Location", "https://github.com/mwar-ru/mwPWDTT_windows/releases/tag/v1.6.0-st.23")
			w.WriteHeader(http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldAPI := githubLatestReleaseURL
	oldWeb := githubWebLatestRedirectURL
	githubLatestReleaseURL = srv.URL + "/api/latest"
	githubWebLatestRedirectURL = srv.URL + "/web/latest"
	defer func() {
		githubLatestReleaseURL = oldAPI
		githubWebLatestRedirectURL = oldWeb
	}()

	info, err := CheckUpdate("1.6.0-st.22")
	if err != nil {
		t.Fatalf("CheckUpdate primary redirect failed: %v", err)
	}
	if apiHits.Load() != 0 {
		t.Fatalf("expected 0 API hits when web redirect succeeds, got %d", apiHits.Load())
	}
	if !info.Available || info.Version != "1.6.0-st.23" {
		t.Fatalf("expected available update 1.6.0-st.23, got %+v", info)
	}
	if info.AssetName != "mwPWDTT_windows-amd64-v1.6.0-st.23.zip" {
		t.Fatalf("unexpected AssetName: %q", info.AssetName)
	}
	if info.ChecksumsURL == "" {
		t.Fatalf("expected ChecksumsURL to be populated")
	}
}

func TestFetchReleaseViaAPICachesETagAndHandles304(t *testing.T) {
	updateAPICacheMu.Lock()
	updateAPICachedETag = ""
	updateAPICachedRel = nil
	updateAPIRateLimitEnd = time.Time{}
	updateAPICacheMu.Unlock()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v23-etag"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v23-etag"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"tag_name":"v1.6.0-st.23","html_url":"https://github.com/mwar-ru/mwPWDTT_windows/releases/tag/v1.6.0-st.23","body":"notes","assets":[]}`))
	}))
	defer srv.Close()

	rel1, err := fetchReleaseViaAPI(srv.URL, false)
	if err != nil || rel1.TagName != "v1.6.0-st.23" {
		t.Fatalf("first fetch failed: %v, %+v", err, rel1)
	}
	rel2, err := fetchReleaseViaAPI(srv.URL, false)
	if err != nil || rel2.TagName != "v1.6.0-st.23" {
		t.Fatalf("cached 304 fetch failed: %v, %+v", err, rel2)
	}
}

func TestCheckUpdateReturnsCurrentVersionNotesAndReinstallAssets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/web/latest":
			w.Header().Set("Location", "https://github.com/mwar-ru/mwPWDTT_windows/releases/tag/v1.6.0-st.24")
			w.WriteHeader(http.StatusFound)
		case "/raw/v1.6.0-st.24/RELEASE_NOTES.md":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("## Что нового в v1.6.0-st.24\n- Просмотр описания текущей версии"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldWeb := githubWebLatestRedirectURL
	oldRaw := githubRawReleaseNotesFmt
	githubWebLatestRedirectURL = srv.URL + "/web/latest"
	githubRawReleaseNotesFmt = srv.URL + "/raw/%s/RELEASE_NOTES.md"
	defer func() {
		githubWebLatestRedirectURL = oldWeb
		githubRawReleaseNotesFmt = oldRaw
	}()

	info, err := CheckUpdate("1.6.0-st.24")
	if err != nil {
		t.Fatalf("CheckUpdate current version failed: %v", err)
	}
	if info.Available {
		t.Fatalf("expected Available=false for current version, got true")
	}
	if info.Version != "1.6.0-st.24" {
		t.Fatalf("expected Version=1.6.0-st.24, got %q", info.Version)
	}
	if info.Body == "" {
		t.Fatalf("expected release notes Body to be populated for current version")
	}
	if info.AssetName != "mwPWDTT_windows-amd64-v1.6.0-st.24.zip" || info.URL == "" || info.ChecksumsURL == "" {
		t.Fatalf("expected reinstall asset metadata, got %+v", info)
	}
}

func TestPostUpdateLaunchForcesVisibleWindowAndReturnsNotice(t *testing.T) {
	tmpDir := t.TempDir()
	st := &Store{baseDir: tmpDir}
	_ = st.SaveSettings(AppSettings{
		StartMinimized:      true,
		LastRunningVersion:  "1.6.0-st.25",
		PostUpdateShowNotes: true,
		PostUpdateNotesBody: "## Что нового в v1.6.0-st.26",
	})

	app := &App{store: st}
	if app.ShouldStartHidden() {
		t.Fatalf("expected ShouldStartHidden() == false on post-update launch even when StartMinimized is true")
	}
	notice := app.GetPostUpdateNotice()
	if notice == nil || notice.Version != Version || notice.Body != "## Что нового в v1.6.0-st.26" {
		t.Fatalf("unexpected post-update notice: %+v", notice)
	}
	app.DismissPostUpdateNotice()
	if app.GetPostUpdateNotice() != nil {
		t.Fatalf("expected nil notice after DismissPostUpdateNotice()")
	}

	reloaded := st.LoadSettings()
	if reloaded.PostUpdateShowNotes || reloaded.LastRunningVersion != Version {
		t.Fatalf("expected config.json to clear PostUpdateShowNotes and update LastRunningVersion, got %+v", reloaded)
	}
}

func TestTesterPersistsSummariesAndSNIResultsInConfigJSON(t *testing.T) {
	tmpDir := t.TempDir()
	st := &Store{baseDir: tmpDir}

	bt := &byedpiTesterState{}
	bt.initStore(st)
	bt.saveSNIResult(ByeDPISNITestResult{
		SNI:          "ya.ru",
		PassedChecks: 16,
		TotalChecks:  16,
		AvgPingMs:    38,
		SuccessRate:  100,
		Strategy:     "bbdpi_05",
	})
	bt.saveSNIResult(ByeDPISNITestResult{
		SNI:          "vk.com",
		PassedChecks: 12,
		TotalChecks:  16,
		AvgPingMs:    55,
		SuccessRate:  75,
		Strategy:     "bbdpi_05",
	})
	bt.saveSummary(ZapretStrategySummary{
		Strategy:     "bbdpi_05",
		PassedChecks: 16,
		TotalChecks:  16,
		AvgPingMs:    38,
		SuccessRate:  100,
		TestedSNI:    "ya.ru",
	})

	cfg := st.LoadSettings()
	if len(cfg.ByeDPISNITestSummaries) != 2 {
		t.Fatalf("expected 2 SNI summaries in config.json, got %d", len(cfg.ByeDPISNITestSummaries))
	}
	if !cfg.ByeDPISNITestSummaries["ya.ru"].Best {
		t.Fatalf("expected ya.ru to be marked Best in config.json")
	}
	if cfg.ByeDPITestSummaries["bbdpi_05"].PassedChecks != 16 {
		t.Fatalf("expected bbdpi_05 summary persisted in config.json")
	}
}

func TestSetByeDPIConfigPreservesSNIAndAtomicWindowSave(t *testing.T) {
	tmpDir := t.TempDir()
	st := &Store{baseDir: tmpDir}
	app := &App{store: st}

	if _, err := app.SetByeDPIConfig("", "bbdpi_05", "gosuslugi.ru", true); err != nil {
		t.Fatalf("SetByeDPIConfig failed: %v", err)
	}
	// Calling SetByeDPIConfig with empty sni must preserve existing ByeDPISNI
	if _, err := app.SetByeDPIConfig("", "bbdpi_07", "", true); err != nil {
		t.Fatalf("SetByeDPIConfig empty sni failed: %v", err)
	}
	// Saving window state atomically must never revert ByeDPISNI or ByeDPIStrategy
	app.SaveWindowState(1200, 760, false)

	cfg := st.LoadSettings()
	if cfg.ByeDPISNI != "gosuslugi.ru" {
		t.Fatalf("expected ByeDPISNI preserved as gosuslugi.ru, got %q", cfg.ByeDPISNI)
	}
	if cfg.ByeDPIStrategy != "bbdpi_07" {
		t.Fatalf("expected ByeDPIStrategy bbdpi_07, got %q", cfg.ByeDPIStrategy)
	}
	if cfg.WindowWidth != 1200 || cfg.WindowHeight != 760 {
		t.Fatalf("expected window state 1200x760, got %dx%d", cfg.WindowWidth, cfg.WindowHeight)
	}
}


