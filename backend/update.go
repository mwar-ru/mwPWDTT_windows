package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	githubLatestReleaseURL     = "https://api.github.com/repos/mwar-ru/mwPWDTT_windows/releases/latest"
	githubWebLatestRedirectURL = "https://github.com/mwar-ru/mwPWDTT_windows/releases/latest"
	githubRawReleaseNotesFmt   = "https://raw.githubusercontent.com/mwar-ru/mwPWDTT_windows/%s/RELEASE_NOTES.md"

	updateAPICacheMu      sync.Mutex
	updateAPICachedETag   string
	updateAPICachedRel    *githubReleasePayload
	updateAPIRateLimitEnd time.Time
)

const DefaultCurrentReleaseNotes = `# mwPWDTT_windows v1.6.0-st.26

## Что нового в v1.6.0-st.26
- **Автооткрытие окна и описания обновления после установки**: после установки обновления программа автоматически открывается в развёрнутом окне (даже если включён «Запуск свёрнутым в трей») и сразу показывает модальное окно с описанием установленного обновления.
- **Краткие результаты тестов в списке Fake SNI**: в настройках ByeDPI прямо на плашках SNI отображаются краткие итоги последнего тестирования (` + "`" + `✓ X/Y · Z мс` + "`" + ` и ` + "`" + `★` + "`" + ` для лучшего SNI), чтобы можно было быстро сравнить домены между собой.
- **Кнопка сортировки для SNI и стратегий (ByeDPI и Zapret)**: в блоке Fake SNI, списке стратегий ByeDPI и списке стратегий Zapret добавлена кнопка переключения сортировки:
  - *По результатам тестов* (от лучших к худшим — выбирается **по умолчанию**, если проводились тесты);
  - *По умолчанию* (исходный порядок пресетов);
  - *По алфавиту* (по возрастанию А–Я / A–Z).
- **Единый порядок во всех списках выбора**: порядок стратегий в выпадающих списках на главном экране подключения и в настройках полностью синхронизирован с выбранной сортировкой.
- **Облачное хранение сортировки и результатов тестов в ` + "`" + `config.json` + "`" + `**: выбранные режимы сортировки и последние результаты тестов стратегий и SNI (Zapret и ByeDPI) сохраняются непосредственно в ` + "`" + `config.json` + "`" + ` для удобной облачной синхронизации.`


type UpdateInfo struct {
	Available    bool   `json:"available"`
	Version      string `json:"version"`
	URL          string `json:"url"`
	Body         string `json:"body"`
	ChecksumsURL string `json:"checksumsUrl"`
	AssetName    string `json:"assetName"`
	Error        string `json:"error,omitempty"`
}

func newResilientHTTPClient(timeout time.Duration, usePhysicalNIC bool, followRedirects bool) *http.Client {
	tr := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DisableKeepAlives: true,
	}
	if usePhysicalNIC {
		tr.Proxy = nil
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			dCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			return dialDirectPhysical(dCtx, network, addr)
		}
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
	if !followRedirects {
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return client
}

type githubReleasePayload struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Body    string `json:"body"`
	Assets  []struct {
		BrowserDownloadURL string `json:"browser_download_url"`
		Name               string `json:"name"`
	} `json:"assets"`
}

func fetchReleaseViaAPI(apiURL string, usePhysical bool) (*githubReleasePayload, error) {
	updateAPICacheMu.Lock()
	etag := updateAPICachedETag
	cachedRel := updateAPICachedRel
	rateLimitEnd := updateAPIRateLimitEnd
	updateAPICacheMu.Unlock()

	if !rateLimitEnd.IsZero() && time.Now().Before(rateLimitEnd) {
		if cachedRel != nil {
			return cachedRel, nil
		}
		return nil, fmt.Errorf("github api rate-limited until %s", rateLimitEnd.Format(time.RFC3339))
	}

	client := newResilientHTTPClient(8*time.Second, usePhysical, true)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mwPWDTT_windows")
	req.Header.Set("Accept", "application/vnd.github+json")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified && cachedRel != nil {
		return cachedRel, nil
	}

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		var backoff time.Time
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if sec, convErr := strconv.Atoi(ra); convErr == nil && sec > 0 {
				backoff = time.Now().Add(time.Duration(sec) * time.Second)
			}
		}
		if backoff.IsZero() {
			if reset := strings.TrimSpace(resp.Header.Get("X-RateLimit-Reset")); reset != "" {
				if ts, convErr := strconv.ParseInt(reset, 10, 64); convErr == nil && ts > time.Now().Unix() {
					backoff = time.Unix(ts, 0)
				}
			}
		}
		if backoff.IsZero() {
			backoff = time.Now().Add(15 * time.Minute)
		}
		updateAPICacheMu.Lock()
		updateAPIRateLimitEnd = backoff
		updateAPICacheMu.Unlock()
		return nil, fmt.Errorf("github api status: %d", resp.StatusCode)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api status: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	var release githubReleasePayload
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	if strings.TrimSpace(release.TagName) == "" {
		return nil, fmt.Errorf("empty release tag_name")
	}

	if newETag := strings.TrimSpace(resp.Header.Get("ETag")); newETag != "" {
		updateAPICacheMu.Lock()
		updateAPICachedETag = newETag
		updateAPICachedRel = &release
		updateAPIRateLimitEnd = time.Time{}
		updateAPICacheMu.Unlock()
	}

	return &release, nil
}

// fetchReleaseViaWebRedirect resolves the latest release tag via github.com/.../releases/latest
// 302 redirect, consuming zero unauthenticated REST API quota (60 req/hr limit).
func fetchReleaseViaWebRedirect(webLatestURL string, usePhysical bool) (*githubReleasePayload, error) {
	client := newResilientHTTPClient(8*time.Second, usePhysical, false)
	req, err := http.NewRequest(http.MethodGet, webLatestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mwPWDTT_windows")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("web redirect error: %w", err)
	}
	_ = resp.Body.Close()

	loc := strings.TrimSpace(resp.Header.Get("Location"))
	if loc == "" && resp.Request != nil && resp.Request.URL != nil {
		loc = resp.Request.URL.String()
	}
	const marker = "/releases/tag/"
	idx := strings.Index(loc, marker)
	if idx < 0 {
		return nil, fmt.Errorf("no release tag in redirect location (status %d)", resp.StatusCode)
	}
	tag := strings.TrimSpace(loc[idx+len(marker):])
	if q := strings.IndexAny(tag, "?#/"); q >= 0 {
		tag = tag[:q]
	}
	if tag == "" {
		return nil, fmt.Errorf("empty tag in redirect location")
	}

	zipName := fmt.Sprintf("mwPWDTT_windows-amd64-%s.zip", tag)
	dlBase := fmt.Sprintf("https://github.com/mwar-ru/mwPWDTT_windows/releases/download/%s", tag)
	htmlURL := fmt.Sprintf("https://github.com/mwar-ru/mwPWDTT_windows/releases/tag/%s", tag)

	notesBody := fetchReleaseNotesForTag(tag, usePhysical)

	rel := &githubReleasePayload{
		TagName: tag,
		HTMLURL: htmlURL,
		Body:    notesBody,
	}
	rel.Assets = append(rel.Assets,
		struct {
			BrowserDownloadURL string `json:"browser_download_url"`
			Name               string `json:"name"`
		}{
			Name:               zipName,
			BrowserDownloadURL: dlBase + "/" + zipName,
		},
		struct {
			BrowserDownloadURL string `json:"browser_download_url"`
			Name               string `json:"name"`
		}{
			Name:               "SHA256SUMS.txt",
			BrowserDownloadURL: dlBase + "/SHA256SUMS.txt",
		},
	)
	return rel, nil
}

func fetchReleaseNotesForTag(tag string, usePhysical bool) string {
	notesClient := newResilientHTTPClient(5*time.Second, usePhysical, true)
	notesReq, err := http.NewRequest(http.MethodGet, fmt.Sprintf(githubRawReleaseNotesFmt, tag), nil)
	if err != nil {
		return ""
	}
	notesReq.Header.Set("User-Agent", "mwPWDTT_windows")
	nResp, nErr := notesClient.Do(notesReq)
	if nErr != nil {
		return ""
	}
	defer nResp.Body.Close()
	if nResp.StatusCode != http.StatusOK {
		return ""
	}
	raw, rErr := io.ReadAll(io.LimitReader(nResp.Body, 64*1024))
	if rErr != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func CheckUpdate(currentVersion string) (*UpdateInfo, error) {
	var release *githubReleasePayload
	var lastErr error

	// Primary path: github.com/.../releases/latest 302 redirect (0 GitHub REST API quota used).
	for _, phys := range []bool{false, true} {
		rel, err := fetchReleaseViaWebRedirect(githubWebLatestRedirectURL, phys)
		if err == nil {
			release = rel
			break
		}
		lastErr = err
	}

	// Secondary fallback: api.github.com with ETag/If-None-Match caching and 403/429 backoff.
	if release == nil {
		for _, phys := range []bool{false, true} {
			rel, err := fetchReleaseViaAPI(githubLatestReleaseURL, phys)
			if err == nil {
				release = rel
				break
			}
			lastErr = err
		}
	}

	if release == nil {
		return nil, lastErr
	}

	latest := strings.TrimPrefix(strings.TrimSpace(release.TagName), "v")
	current := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	newer := isNewer(latest, current)
	log.Printf("[UPDATE] Release: %s, Current: %s, isNewer: %v", latest, current, newer)

	var downloadURL, checksumsURL, assetName string
	for _, asset := range release.Assets {
		low := strings.ToLower(asset.Name)
		if strings.HasSuffix(low, ".zip") && strings.Contains(low, "windows") && downloadURL == "" {
			downloadURL = asset.BrowserDownloadURL
			assetName = asset.Name
		}
		if low == "sha256sums.txt" {
			checksumsURL = asset.BrowserDownloadURL
		}
	}
	if downloadURL == "" {
		downloadURL = release.HTMLURL
	}

	body := strings.TrimSpace(release.Body)
	if !newer {
		// Current version is already up-to-date: return its release notes and reinstall asset URLs.
		if body == "" {
			body = ResolveCurrentReleaseNotes(current)
		}
		return &UpdateInfo{
			Available:    false,
			Version:      current,
			URL:          downloadURL,
			Body:         body,
			ChecksumsURL: checksumsURL,
			AssetName:    assetName,
		}, nil
	}

	return &UpdateInfo{
		Available:    true,
		Version:      latest,
		URL:          downloadURL,
		Body:         body,
		ChecksumsURL: checksumsURL,
		AssetName:    assetName,
	}, nil
}

// ResolveCurrentReleaseNotes fetches RELEASE_NOTES.md for the given version tag from GitHub,
// falling back to DefaultCurrentReleaseNotes when offline or before tag release notes propagate.
func ResolveCurrentReleaseNotes(currentVersion string) string {
	current := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	if current != "" {
		for _, phys := range []bool{false, true} {
			if fetched := fetchReleaseNotesForTag("v"+current, phys); fetched != "" {
				return fetched
			}
		}
	}
	return DefaultCurrentReleaseNotes
}

func isNewer(a, b string) bool {
	av := parseVersion(a)
	bv := parseVersion(b)
	for i := 0; i < 4; i++ {
		if av[i] > bv[i] {
			return true
		}
		if av[i] < bv[i] {
			return false
		}
	}
	return false
}

func parseVersion(v string) [4]int {
	var result [4]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	mainPart := v
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		mainPart = v[:idx]
		suf := strings.ToLower(v[idx+1:])
		if strings.HasPrefix(suf, "st.") {
			num := suf[3:]
			if cut := strings.IndexAny(num, "-+."); cut >= 0 {
				num = num[:cut]
			}
			if n, err := strconv.Atoi(num); err == nil {
				result[3] = n
			}
		}
	}
	parts := strings.SplitN(mainPart, ".", 3)
	for i, p := range parts {
		if n, err := strconv.Atoi(p); err == nil {
			result[i] = n
		}
	}
	return result
}

func parseSHA256ForAsset(content, assetName string) string {
	target := strings.ToLower(strings.TrimSpace(assetName))
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.ToLower(strings.TrimPrefix(fields[1], "*")) == target {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}
