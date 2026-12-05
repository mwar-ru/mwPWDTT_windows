package backend

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	RecommendedByeDPIVersion = "0.17.3"
	ByeDPIReleasesPageURL    = "https://github.com/hufrea/byedpi/releases"
	byedpiLatestReleaseAPI   = "https://api.github.com/repos/hufrea/byedpi/releases/latest"
	byedpiTagReleaseAPIFmt   = "https://api.github.com/repos/hufrea/byedpi/releases/tags/%s"
	byedpiVersionFileName    = "byedpi.version"
)

var byedpiReleaseAPIURL = byedpiLatestReleaseAPI

func writeByeDPIVersionFile(dir, ver string) error {
	ver = normalizeZapretVersion(ver)
	if dir == "" || ver == "" {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, byedpiVersionFileName), []byte(ver+"\n"), 0o644)
}

func readInstalledByeDPIVersion(dir, ciadpiPath string) string {
	if dir != "" {
		verFile := filepath.Join(dir, byedpiVersionFileName)
		if raw, err := os.ReadFile(verFile); err == nil {
			if v := normalizeZapretVersion(string(raw)); v != "" {
				return v
			}
		}
	}
	if ciadpiPath != "" && fileExists(ciadpiPath) {
		cmd := exec.Command(ciadpiPath, "--version")
		configureHiddenCmd(cmd)
		if out, err := cmd.CombinedOutput(); err == nil {
			fields := strings.Fields(strings.TrimSpace(string(out)))
			if len(fields) > 0 {
				v := normalizeZapretVersion(fields[len(fields)-1])
				if v != "" {
					if strings.Count(v, ".") == 1 {
						v = "0." + v
					}
					_ = writeByeDPIVersionFile(dir, v)
					return v
				}
			}
		}
	}
	return ""
}

func buildByeDPISyntheticRelease(tag string) zapretGitHubRelease {
	clean := normalizeZapretVersion(tag)
	shortVer := strings.TrimPrefix(clean, "0.")
	assetName := fmt.Sprintf("byedpi-%s-x86_64-w64.zip", shortVer)
	dlTag := tag
	if !strings.HasPrefix(strings.ToLower(dlTag), "v") {
		dlTag = "v" + clean
	}
	return zapretGitHubRelease{
		TagName: dlTag,
		Assets: []zapretGitHubAsset{
			{
				Name:               assetName,
				BrowserDownloadURL: fmt.Sprintf("https://github.com/hufrea/byedpi/releases/download/%s/%s", dlTag, assetName),
			},
		},
	}
}

func fetchByeDPILatestViaWebRedirect(usePhysical bool) (zapretGitHubRelease, error) {
	client := newResilientHTTPClient(10*time.Second, usePhysical, false)
	req, err := http.NewRequest(http.MethodGet, "https://github.com/hufrea/byedpi/releases/latest", nil)
	if err != nil {
		return zapretGitHubRelease{}, err
	}
	req.Header.Set("User-Agent", "mwPWDTT-ByeDPIUpdater")
	resp, err := client.Do(req)
	if err != nil {
		return zapretGitHubRelease{}, err
	}
	_ = resp.Body.Close()

	loc := strings.TrimSpace(resp.Header.Get("Location"))
	const marker = "/releases/tag/"
	idx := strings.Index(loc, marker)
	if idx < 0 {
		return zapretGitHubRelease{}, fmt.Errorf("не удалось определить последний релиз ByeDPI (HTTP %d)", resp.StatusCode)
	}
	tag := strings.TrimSpace(loc[idx+len(marker):])
	if q := strings.IndexAny(tag, "?#/"); q >= 0 {
		tag = tag[:q]
	}
	if normalizeZapretVersion(tag) == "" {
		return zapretGitHubRelease{}, fmt.Errorf("пустой тег релиза ByeDPI")
	}
	return buildByeDPISyntheticRelease(tag), nil
}

func fetchByeDPIReleaseByURL(apiURL string, usePhysical bool) (zapretGitHubRelease, error) {
	client := newResilientHTTPClient(15*time.Second, usePhysical, true)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return zapretGitHubRelease{}, err
	}
	req.Header.Set("User-Agent", "mwPWDTT-ByeDPIUpdater")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return zapretGitHubRelease{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return zapretGitHubRelease{}, fmt.Errorf("GitHub API вернул HTTP %d", resp.StatusCode)
	}

	var rel zapretGitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return zapretGitHubRelease{}, err
	}
	return rel, nil
}

func fetchLatestByeDPIRelease() (zapretGitHubRelease, error) {
	var lastErr error
	for _, phys := range []bool{false, true} {
		rel, err := fetchByeDPIReleaseByURL(byedpiReleaseAPIURL, phys)
		if err == nil && normalizeZapretVersion(rel.TagName) != "" {
			return rel, nil
		}
		lastErr = err
	}
	if byedpiReleaseAPIURL == byedpiLatestReleaseAPI {
		for _, phys := range []bool{false, true} {
			if rel, err := fetchByeDPILatestViaWebRedirect(phys); err == nil {
				return rel, nil
			}
		}
	}
	return zapretGitHubRelease{}, lastErr
}

func fetchTargetByeDPIRelease(targetVersion string) (zapretGitHubRelease, error) {
	clean := normalizeZapretVersion(targetVersion)
	if clean == "" || strings.EqualFold(clean, "latest") || byedpiReleaseAPIURL != byedpiLatestReleaseAPI {
		return fetchLatestByeDPIRelease()
	}

	for _, tag := range []string{"v" + clean, clean} {
		for _, phys := range []bool{false, true} {
			rel, err := fetchByeDPIReleaseByURL(fmt.Sprintf(byedpiTagReleaseAPIFmt, tag), phys)
			if err == nil && normalizeZapretVersion(rel.TagName) != "" {
				return rel, nil
			}
		}
	}
	return buildByeDPISyntheticRelease(clean), nil
}

// CheckByeDPIUpdate queries GitHub for the latest hufrea/byedpi release and returns enriched ByeDPIInfo.
func CheckByeDPIUpdate(s AppSettings) ByeDPIInfo {
	info := DiscoverByeDPI(s)
	rel, err := fetchLatestByeDPIRelease()
	if err != nil {
		info.UpdateError = err.Error()
		return info
	}
	latest := normalizeZapretVersion(rel.TagName)
	info.LatestVersion = latest
	if latest != "" {
		if !info.Found || info.InstalledVersion == "" {
			info.UpdateAvailable = true
		} else if info.InstalledVersion != latest && isNewer(latest, info.InstalledVersion) {
			info.UpdateAvailable = true
		}
	}
	return info
}

// UpdateByeDPIDir downloads and installs hufrea/byedpi (byedpi-*-x86_64-w64.zip) into the resolved ByeDPI folder.
func UpdateByeDPIDir(s AppSettings, targetVersion string, logf func(level, msg string)) (ByeDPIInfo, error) {
	logMsg := func(level, msg string) {
		if logf != nil {
			logf(level, msg)
		}
	}

	info := DiscoverByeDPI(s)
	targetDir := strings.TrimSpace(info.ResolvedDir)
	if targetDir == "" {
		targetDir = strings.TrimSpace(s.ByeDPIDir)
	}
	if targetDir == "" {
		return info, fmt.Errorf("папка ByeDPI не задана")
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return info, fmt.Errorf("создание папки %s: %w", targetDir, err)
	}

	rel, err := fetchTargetByeDPIRelease(targetVersion)
	if err != nil {
		return info, fmt.Errorf("получение релиза ByeDPI с GitHub: %w", err)
	}
	targetVer := normalizeZapretVersion(rel.TagName)
	if targetVer == "" {
		return info, fmt.Errorf("пустой тег релиза ByeDPI")
	}

	var chosenAsset *zapretGitHubAsset
	for i := range rel.Assets {
		a := &rel.Assets[i]
		lower := strings.ToLower(a.Name)
		if strings.Contains(lower, "x86_64-w64") && strings.HasSuffix(lower, ".zip") {
			chosenAsset = a
			break
		}
	}
	if chosenAsset == nil {
		for i := range rel.Assets {
			a := &rel.Assets[i]
			lower := strings.ToLower(a.Name)
			if strings.Contains(lower, "w64") && strings.HasSuffix(lower, ".zip") {
				chosenAsset = a
				break
			}
		}
	}
	if chosenAsset == nil || chosenAsset.BrowserDownloadURL == "" {
		return info, fmt.Errorf("в релизе %s не найден Windows x86_64 архив ByeDPI", rel.TagName)
	}

	if byedpi.Stop() {
		logMsg("INFO", "[ByeDPI] Остановлен процесс ciadpi.exe перед установкой v"+targetVer)
	}

	logMsg("INFO", fmt.Sprintf("[ByeDPI] Скачивание %s (v%s)...", chosenAsset.Name, targetVer))
	tmpZip, err := os.CreateTemp("", "byedpi-update-*.zip")
	if err != nil {
		return info, fmt.Errorf("создание временного файла: %w", err)
	}
	tmpZipPath := tmpZip.Name()
	defer os.Remove(tmpZipPath)

	dlClient := newResilientHTTPClient(2*time.Minute, false, true)
	dlReq, err := http.NewRequest(http.MethodGet, chosenAsset.BrowserDownloadURL, nil)
	if err != nil {
		tmpZip.Close()
		return info, err
	}
	dlReq.Header.Set("User-Agent", "mwPWDTT-ByeDPIUpdater")
	dlResp, err := dlClient.Do(dlReq)
	if err != nil {
		tmpZip.Close()
		return info, fmt.Errorf("скачивание архива ByeDPI: %w", err)
	}
	if dlResp.StatusCode != http.StatusOK {
		dlResp.Body.Close()
		tmpZip.Close()
		return info, fmt.Errorf("ошибка скачивания архива ByeDPI: HTTP %d", dlResp.StatusCode)
	}

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpZip, hasher), dlResp.Body); err != nil {
		dlResp.Body.Close()
		tmpZip.Close()
		return info, fmt.Errorf("запись архива ByeDPI: %w", err)
	}
	dlResp.Body.Close()
	tmpZip.Close()

	actualHash := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
	if strings.HasPrefix(strings.ToLower(chosenAsset.Digest), "sha256:") {
		expectedHash := strings.ToLower(strings.TrimPrefix(strings.ToLower(chosenAsset.Digest), "sha256:"))
		if expectedHash != "" && actualHash != expectedHash {
			return info, fmt.Errorf("ошибка проверки SHA-256 архива ByeDPI (ожидался %s, получен %s)", expectedHash, actualHash)
		}
		logMsg("INFO", "[ByeDPI] SHA-256 архива успешно проверен")
	}

	if err := extractByeDPIZip(tmpZipPath, targetDir); err != nil {
		return info, fmt.Errorf("распаковка архива ByeDPI: %w", err)
	}
	_ = writeByeDPIVersionFile(targetDir, targetVer)

	logMsg("INFO", fmt.Sprintf("[ByeDPI] Установлена версия v%s в %s", targetVer, targetDir))
	updated := CheckByeDPIUpdate(s)
	if updated.InstalledVersion == "" {
		updated.InstalledVersion = targetVer
	}
	return updated, nil
}

func extractByeDPIZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	cleanDest := filepath.Clean(destDir)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		baseName := filepath.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if baseName == "" || baseName == "." || baseName == ".." {
			continue
		}
		targetPath := filepath.Join(cleanDest, baseName)
		if !strings.HasPrefix(filepath.Clean(targetPath), cleanDest+string(filepath.Separator)) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

var (
	byebyedpiStrategiesListURL = "https://raw.githubusercontent.com/romanvht/ByeByeDPI/master/app/src/main/assets/proxytest_strategies.list"
	byebyedpiTestSettingsURL   = "https://raw.githubusercontent.com/romanvht/ByeByeDPI/master/app/src/main/res/xml/proxy_test_settings.xml"
	byebyedpiUISettingsURL     = "https://raw.githubusercontent.com/romanvht/ByeByeDPI/master/app/src/main/res/xml/byedpi_ui_settings.xml"
)

func fetchRawTextResilient(url string) (string, error) {
	var lastErr error
	for _, phys := range []bool{false, true} {
		client := newResilientHTTPClient(15*time.Second, phys, true)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "mwPWDTT-ByeDPISync")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && rerr == nil {
			return string(body), nil
		}
		if rerr != nil {
			lastErr = rerr
		} else {
			lastErr = fmt.Errorf("HTTP %d (%s)", resp.StatusCode, url)
		}
	}
	return "", lastErr
}

func extractXMLDefaultValuesForKeys(xmlContent string, keys ...string) []string {
	var out []string
	blocks := strings.Split(xmlContent, "<EditTextPreference")
	for _, blk := range blocks[1:] {
		if end := strings.Index(blk, "/>"); end >= 0 {
			blk = blk[:end]
		}
		matchedKey := false
		for _, k := range keys {
			if strings.Contains(blk, `android:key="`+k+`"`) {
				matchedKey = true
				break
			}
		}
		if !matchedKey {
			continue
		}
		const marker = `android:defaultValue="`
		if idx := strings.Index(blk, marker); idx >= 0 {
			rest := blk[idx+len(marker):]
			if q := strings.IndexByte(rest, '"'); q >= 0 {
				val := strings.TrimSpace(rest[:q])
				if val != "" && strings.Contains(val, ".") {
					out = append(out, val)
				}
			}
		}
	}
	return out
}

func extractSNIsFromStrategiesList(strategiesRaw string) []string {
	var out []string
	for _, line := range strings.Split(strategiesRaw, "\n") {
		tokens := splitBatchCommandLine(line)
		for i := 0; i < len(tokens); i++ {
			tok := strings.TrimSpace(tokens[i])
			var cand string
			if (tok == "-n" || tok == "--fake-sni") && i+1 < len(tokens) {
				cand = tokens[i+1]
				i++
			} else if strings.HasPrefix(tok, "--fake-sni=") {
				cand = strings.TrimPrefix(tok, "--fake-sni=")
			} else if strings.HasPrefix(tok, "-n") && len(tok) > 2 {
				cand = tok[2:]
			}
			cand = strings.TrimSpace(strings.Trim(cand, "\"'"))
			if cand != "" && !strings.EqualFold(cand, "{sni}") && !strings.EqualFold(cand, "%s") && strings.Contains(cand, ".") {
				out = append(out, cand)
			}
		}
	}
	return out
}

// MergeByeByeDPIStrategiesAndSNIs additively merges new strategies from ByeByeDPI's proxytest_strategies.list
// and recommended SNIs into AppSettings without deleting any existing presets, synced strategies, or SNIs.
func MergeByeByeDPIStrategiesAndSNIs(s *AppSettings, strategiesRaw string, discoveredSNIs []string) (addedStrategies int, addedSNIs []string) {
	existingKeys := make(map[string]bool)
	for _, p := range builtinByeDPIPresets {
		if k := normalizeByeDPIStrategyKey(p.Args); k != "" {
			existingKeys[k] = true
		}
	}
	for _, sc := range s.ByeDPISyncedStrategies {
		if k := normalizeByeDPIStrategyKey(sc.Args); k != "" {
			existingKeys[k] = true
		}
	}
	for _, cu := range s.ByeDPICustomStrategies {
		if k := normalizeByeDPIStrategyKey(cu.Args); k != "" {
			existingKeys[k] = true
		}
	}

	nextNum := len(builtinByeDPIPresets) + len(s.ByeDPISyncedStrategies)
	for _, rawLine := range strings.Split(strategiesRaw, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		cleanTokens := SanitizeByeDPIArgsForWindows(line, "{sni}")
		if len(cleanTokens) == 0 {
			continue
		}
		cleanArgs := strings.Join(cleanTokens, " ")
		key := strings.ToLower(cleanArgs)
		if existingKeys[key] {
			continue
		}
		existingKeys[key] = true
		nextNum++
		s.ByeDPISyncedStrategies = append(s.ByeDPISyncedStrategies, ByeDPICustomStrategy{
			ID:   fmt.Sprintf("bbdpi_sync_%d", nextNum),
			Name: describeSyncedByeDPIArgs(cleanArgs, nextNum),
			Args: cleanArgs,
		})
		addedStrategies++
	}

	activeSNIs := make(map[string]bool)
	for _, existing := range buildByeDPISNIList(*s) {
		activeSNIs[strings.ToLower(existing)] = true
	}

	allCandSNIs := append([]string(nil), discoveredSNIs...)
	allCandSNIs = append(allCandSNIs, extractSNIsFromStrategiesList(strategiesRaw)...)

	for _, rawSNI := range allCandSNIs {
		cand := strings.TrimSpace(strings.Trim(rawSNI, "\"'"))
		if cand == "" || strings.EqualFold(cand, "{sni}") || strings.EqualFold(cand, "%s") || !strings.Contains(cand, ".") {
			continue
		}
		lower := strings.ToLower(cand)
		if activeSNIs[lower] {
			continue
		}
		activeSNIs[lower] = true

		// Un-remove if it was previously in ByeDPIRemovedSNIs
		if len(s.ByeDPIRemovedSNIs) > 0 {
			var keepRemoved []string
			for _, rem := range s.ByeDPIRemovedSNIs {
				if !strings.EqualFold(strings.TrimSpace(rem), cand) {
					keepRemoved = append(keepRemoved, rem)
				}
			}
			s.ByeDPIRemovedSNIs = keepRemoved
		}

		isDefault := false
		for _, def := range defaultByeDPISNIPresets {
			if strings.EqualFold(def, cand) {
				isDefault = true
				break
			}
		}
		if !isDefault {
			alreadyCustom := false
			for _, cu := range s.ByeDPICustomSNIs {
				if strings.EqualFold(strings.TrimSpace(cu), cand) {
					alreadyCustom = true
					break
				}
			}
			if !alreadyCustom {
				s.ByeDPICustomSNIs = append(s.ByeDPICustomSNIs, cand)
			}
		}
		addedSNIs = append(addedSNIs, cand)
	}

	return addedStrategies, addedSNIs
}

// SyncByeDPIFromGitHub fetches the latest proxytest_strategies.list and recommended SNIs
// from romanvht/ByeByeDPI on GitHub and additively merges missing entries into AppSettings.
func SyncByeDPIFromGitHub(s *AppSettings, logf func(level, msg string)) (ByeDPISyncResult, error) {
	strategiesRaw, err := fetchRawTextResilient(byebyedpiStrategiesListURL)
	if err != nil {
		return ByeDPISyncResult{Info: DiscoverByeDPI(*s)}, fmt.Errorf("загрузка proxytest_strategies.list из romanvht/ByeByeDPI: %w", err)
	}

	var extraSNIs []string
	if testXML, err := fetchRawTextResilient(byebyedpiTestSettingsURL); err == nil {
		extraSNIs = append(extraSNIs, extractXMLDefaultValuesForKeys(testXML, "byedpi_proxytest_sni")...)
	}
	if uiXML, err := fetchRawTextResilient(byebyedpiUISettingsURL); err == nil {
		extraSNIs = append(extraSNIs, extractXMLDefaultValuesForKeys(uiXML, "byedpi_fake_sni")...)
	}

	addedStrats, addedSNIs := MergeByeByeDPIStrategiesAndSNIs(s, strategiesRaw, extraSNIs)
	info := DiscoverByeDPI(*s)
	if logf != nil {
		logf("INFO", fmt.Sprintf("[ByeDPI Sync] Синхронизация с romanvht/ByeByeDPI завершена: новых стратегий +%d, новых SNI +%d (всего стратегий: %d, SNI: %d)",
			addedStrats, len(addedSNIs), len(info.Strategies), len(info.SNIPresets)))
	}
	return ByeDPISyncResult{
		AddedStrategies: addedStrats,
		AddedSNIs:       addedSNIs,
		TotalStrategies: len(info.Strategies),
		TotalSNIs:       len(info.SNIPresets),
		Info:            info,
	}, nil
}
