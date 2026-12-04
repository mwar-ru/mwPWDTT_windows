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
	"path/filepath"
	"strings"
	"time"
)

const (
	RecommendedZapretVersion = "2.0.0"
	ZapretReleasesPageURL    = "https://github.com/Flowseal/zapret-discord-youtube/releases"
	zapretLatestReleaseAPI   = "https://api.github.com/repos/Flowseal/zapret-discord-youtube/releases/latest"
	zapretTagReleaseAPIFmt   = "https://api.github.com/repos/Flowseal/zapret-discord-youtube/releases/tags/%s"
	zapretVersionFileName    = "zapret.version"
)

var zapretReleaseAPIURL = zapretLatestReleaseAPI

type zapretGitHubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

type zapretGitHubRelease struct {
	TagName string              `json:"tag_name"`
	Assets  []zapretGitHubAsset `json:"assets"`
}

func normalizeZapretVersion(v string) string {
	v = strings.TrimPrefix(v, "\uFEFF")
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.ToLower(v), "v")
	return strings.TrimSpace(v)
}

func writeZapretVersionFile(dir, ver string) error {
	ver = normalizeZapretVersion(ver)
	if dir == "" || ver == "" {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, zapretVersionFileName), []byte(ver+"\n"), 0o644)
}

// readInstalledZapretVersion reads zapret.version (compatible with the user's .ps1 updater),
// .service/version.txt (used in Zapret 2.0.0+), and falls back to LOCAL_VERSION=... inside service.bat.
func readInstalledZapretVersion(dir string) string {
	if dir == "" {
		return ""
	}
	verFile := filepath.Join(dir, zapretVersionFileName)
	if raw, err := os.ReadFile(verFile); err == nil {
		if v := normalizeZapretVersion(string(raw)); v != "" {
			return v
		}
	}

	svcVerFile := filepath.Join(dir, ".service", "version.txt")
	if raw, err := os.ReadFile(svcVerFile); err == nil {
		if v := normalizeZapretVersion(string(raw)); v != "" {
			_ = writeZapretVersionFile(dir, v)
			return v
		}
	}

	svcFile := filepath.Join(dir, "service.bat")
	if raw, err := os.ReadFile(svcFile); err == nil {
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		for _, line := range lines {
			tl := strings.TrimSpace(line)
			lower := strings.ToLower(tl)
			if strings.HasPrefix(lower, "set ") && strings.Contains(lower, "local_version=") {
				_, after, ok := strings.Cut(tl, "=")
				if ok {
					after = strings.Trim(after, "\"' \t")
					if v := normalizeZapretVersion(after); v != "" {
						_ = writeZapretVersionFile(dir, v)
						return v
					}
				}
			}
		}
	}
	return ""
}

func fetchZapretReleaseByURL(apiURL string, usePhysical bool) (zapretGitHubRelease, error) {
	client := newResilientHTTPClient(15*time.Second, usePhysical, true)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return zapretGitHubRelease{}, err
	}
	req.Header.Set("User-Agent", "mwPWDTT-ZapretUpdater")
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

func buildZapretSyntheticRelease(tag string) zapretGitHubRelease {
	clean := normalizeZapretVersion(tag)
	assetName := fmt.Sprintf("zapret-discord-youtube-%s.zip", clean)
	return zapretGitHubRelease{
		TagName: tag,
		Assets: []zapretGitHubAsset{
			{
				Name:               assetName,
				BrowserDownloadURL: fmt.Sprintf("https://github.com/Flowseal/zapret-discord-youtube/releases/download/%s/%s", tag, assetName),
			},
		},
	}
}

func fetchZapretLatestViaWebRedirect(usePhysical bool) (zapretGitHubRelease, error) {
	client := newResilientHTTPClient(10*time.Second, usePhysical, false)
	req, err := http.NewRequest(http.MethodGet, "https://github.com/Flowseal/zapret-discord-youtube/releases/latest", nil)
	if err != nil {
		return zapretGitHubRelease{}, err
	}
	req.Header.Set("User-Agent", "mwPWDTT-ZapretUpdater")
	resp, err := client.Do(req)
	if err != nil {
		return zapretGitHubRelease{}, err
	}
	_ = resp.Body.Close()

	loc := strings.TrimSpace(resp.Header.Get("Location"))
	const marker = "/releases/tag/"
	idx := strings.Index(loc, marker)
	if idx < 0 {
		return zapretGitHubRelease{}, fmt.Errorf("не удалось определить последний релиз Zapret (HTTP %d)", resp.StatusCode)
	}
	tag := strings.TrimSpace(loc[idx+len(marker):])
	if q := strings.IndexAny(tag, "?#/"); q >= 0 {
		tag = tag[:q]
	}
	if normalizeZapretVersion(tag) == "" {
		return zapretGitHubRelease{}, fmt.Errorf("пустой тег релиза Zapret")
	}
	return buildZapretSyntheticRelease(tag), nil
}

func fetchLatestZapretRelease() (zapretGitHubRelease, error) {
	var lastErr error
	for _, phys := range []bool{false, true} {
		rel, err := fetchZapretReleaseByURL(zapretReleaseAPIURL, phys)
		if err == nil && normalizeZapretVersion(rel.TagName) != "" {
			return rel, nil
		}
		lastErr = err
	}
	if zapretReleaseAPIURL == zapretLatestReleaseAPI {
		for _, phys := range []bool{false, true} {
			if rel, err := fetchZapretLatestViaWebRedirect(phys); err == nil {
				return rel, nil
			}
		}
	}
	return zapretGitHubRelease{}, lastErr
}

func fetchTargetZapretRelease(targetVersion string) (zapretGitHubRelease, error) {
	clean := normalizeZapretVersion(targetVersion)
	if clean == "" || strings.EqualFold(clean, "latest") || zapretReleaseAPIURL != zapretLatestReleaseAPI {
		return fetchLatestZapretRelease()
	}

	for _, tag := range []string{clean, "v" + clean} {
		for _, phys := range []bool{false, true} {
			rel, err := fetchZapretReleaseByURL(fmt.Sprintf(zapretTagReleaseAPIFmt, tag), phys)
			if err == nil && normalizeZapretVersion(rel.TagName) != "" {
				return rel, nil
			}
		}
	}
	return buildZapretSyntheticRelease(clean), nil
}

// CheckZapretUpdate queries GitHub for the latest Flowseal/zapret-discord-youtube release
// and returns enriched ZapretInfo with InstalledVersion, RecommendedVersion, and LatestVersion.
func CheckZapretUpdate(customDir, preferredStrategy string) ZapretInfo {
	info := DiscoverZapret(customDir, preferredStrategy)
	rel, err := fetchLatestZapretRelease()
	if err != nil {
		info.UpdateError = err.Error()
		return info
	}
	latest := normalizeZapretVersion(rel.TagName)
	info.LatestVersion = latest
	if latest != "" {
		if info.InstalledVersion == "" {
			info.UpdateAvailable = true
		} else if info.InstalledVersion != latest && isNewer(latest, info.InstalledVersion) {
			info.UpdateAvailable = true
		}
	}
	return info
}

// UpdateZapretDir downloads and installs either the latest release (when targetVersion == "")
// or a specific release tag (e.g. "2.0.0" for rollback/reinstall), preserving *.ps1 scripts,
// user lists, game_filter.enabled, youtube_ws.enabled, creating ../zapret_backup, and always writing zapret.version.
func UpdateZapretDir(customDir, preferredStrategy, targetVersion string, logf func(level, msg string)) (ZapretInfo, error) {
	logMsg := func(level, msg string) {
		if logf != nil {
			logf(level, msg)
		}
	}

	info := DiscoverZapret(customDir, preferredStrategy)
	targetDir := strings.TrimSpace(info.ResolvedDir)
	if targetDir == "" {
		targetDir = strings.TrimSpace(customDir)
	}
	if targetDir == "" {
		return info, fmt.Errorf("папка zapret не задана — укажите путь в «Настройках mwPWDTT»")
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return info, fmt.Errorf("создание папки %s: %w", targetDir, err)
	}

	rel, err := fetchTargetZapretRelease(targetVersion)
	if err != nil {
		return info, fmt.Errorf("получение релиза GitHub: %w", err)
	}
	targetVer := normalizeZapretVersion(rel.TagName)
	if targetVer == "" {
		return info, fmt.Errorf("пустой тег релиза GitHub")
	}

	wantZipName := fmt.Sprintf("zapret-discord-youtube-%s.zip", targetVer)
	var chosenAsset *zapretGitHubAsset
	for i := range rel.Assets {
		a := &rel.Assets[i]
		if strings.EqualFold(a.Name, wantZipName) {
			chosenAsset = a
			break
		}
	}
	if chosenAsset == nil {
		for i := range rel.Assets {
			a := &rel.Assets[i]
			lower := strings.ToLower(a.Name)
			if strings.HasPrefix(lower, "zapret-discord-youtube-") && strings.HasSuffix(lower, ".zip") {
				chosenAsset = a
				break
			}
		}
	}
	if chosenAsset == nil || chosenAsset.BrowserDownloadURL == "" {
		return info, fmt.Errorf("в релизе %s не найден архив %s", rel.TagName, wantZipName)
	}

	if zapret.Stop() {
		logMsg("INFO", "[Zapret] Остановлен процесс winws перед установкой версии "+targetVer)
	}

	logMsg("INFO", fmt.Sprintf("[Zapret] Скачивание %s (v%s)...", chosenAsset.Name, targetVer))
	tmpZip, err := os.CreateTemp("", "zapret-update-*.zip")
	if err != nil {
		return info, fmt.Errorf("создание временного файла: %w", err)
	}
	tmpZipPath := tmpZip.Name()
	defer os.Remove(tmpZipPath)

	dlClient := &http.Client{Timeout: 2 * time.Minute}
	dlReq, err := http.NewRequest(http.MethodGet, chosenAsset.BrowserDownloadURL, nil)
	if err != nil {
		tmpZip.Close()
		return info, err
	}
	dlReq.Header.Set("User-Agent", "mwPWDTT-ZapretUpdater")
	dlResp, err := dlClient.Do(dlReq)
	if err != nil {
		tmpZip.Close()
		return info, fmt.Errorf("скачивание архива: %w", err)
	}
	if dlResp.StatusCode != http.StatusOK {
		dlResp.Body.Close()
		tmpZip.Close()
		return info, fmt.Errorf("ошибка скачивания архива: HTTP %d", dlResp.StatusCode)
	}

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpZip, hasher), dlResp.Body); err != nil {
		dlResp.Body.Close()
		tmpZip.Close()
		return info, fmt.Errorf("запись архива: %w", err)
	}
	dlResp.Body.Close()
	tmpZip.Close()

	actualHash := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
	if strings.HasPrefix(strings.ToLower(chosenAsset.Digest), "sha256:") {
		expectedHash := strings.ToLower(strings.TrimPrefix(strings.ToLower(chosenAsset.Digest), "sha256:"))
		if expectedHash != "" && actualHash != expectedHash {
			return info, fmt.Errorf("ошибка проверки SHA-256 архива (ожидался %s, получен %s)", expectedHash, actualHash)
		}
		logMsg("INFO", "[Zapret] SHA-256 архива успешно проверен")
	}

	preservedFiles := make(map[string][]byte)
	for _, relPath := range []string{
		filepath.Join("lists", "ipset-exclude-user.txt"),
		filepath.Join("lists", "list-general-user.txt"),
		filepath.Join("lists", "list-exclude-user.txt"),
		filepath.Join("utils", "game_filter.enabled"),
		filepath.Join("utils", "youtube_ws.enabled"),
	} {
		full := filepath.Join(targetDir, relPath)
		if data, err := os.ReadFile(full); err == nil {
			preservedFiles[relPath] = data
		}
	}

	backupDir := filepath.Join(filepath.Dir(targetDir), "zapret_backup")
	_ = os.RemoveAll(backupDir)
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return info, fmt.Errorf("создание папки бэкапа %s: %w", backupDir, err)
	}

	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return info, fmt.Errorf("чтение папки %s: %w", targetDir, err)
	}

	var movedNames []string
	rollback := func() {
		for _, name := range movedNames {
			_ = os.RemoveAll(filepath.Join(targetDir, name))
			_ = os.Rename(filepath.Join(backupDir, name), filepath.Join(targetDir, name))
		}
	}

	for _, e := range entries {
		name := e.Name()
		lower := strings.ToLower(name)
		if !e.IsDir() && (strings.HasSuffix(lower, ".ps1") || strings.EqualFold(name, zapretVersionFileName)) {
			continue
		}
		src := filepath.Join(targetDir, name)
		dst := filepath.Join(backupDir, name)
		if err := os.Rename(src, dst); err != nil {
			if copyErr := copyPathRecursive(src, dst); copyErr != nil {
				rollback()
				return info, fmt.Errorf("резервное копирование %s: %w", name, err)
			}
			_ = os.RemoveAll(src)
		}
		movedNames = append(movedNames, name)
	}

	if err := extractZapretZip(tmpZipPath, targetDir); err != nil {
		logMsg("WARN", fmt.Sprintf("[Zapret] Ошибка распаковки (%v) — откат из бэкапа...", err))
		rollback()
		return info, fmt.Errorf("распаковка архива: %w", err)
	}

	for relPath, data := range preservedFiles {
		dst := filepath.Join(targetDir, relPath)
		_ = os.MkdirAll(filepath.Dir(dst), 0o755)
		_ = os.WriteFile(dst, data, 0o644)
	}
	ensureZapretUserLists(targetDir)

	if err := writeZapretVersionFile(targetDir, targetVer); err != nil {
		logMsg("WARN", fmt.Sprintf("[Zapret] Не удалось записать %s: %v", zapretVersionFileName, err))
	}

	logMsg("INFO", fmt.Sprintf("[Zapret] Установлена версия v%s (бэкап: %s)", targetVer, backupDir))
	updated := CheckZapretUpdate(customDir, preferredStrategy)
	if updated.InstalledVersion == "" {
		updated.InstalledVersion = targetVer
	}
	return updated, nil
}

func extractZapretZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	var fileEntries []*zip.File
	for _, f := range zr.File {
		name := strings.Trim(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if name == "" || f.FileInfo().IsDir() {
			continue
		}
		fileEntries = append(fileEntries, f)
	}

	commonPrefix := ""
	if len(fileEntries) > 0 {
		firstParts := strings.Split(strings.ReplaceAll(fileEntries[0].Name, "\\", "/"), "/")
		if len(firstParts) > 1 {
			cand := firstParts[0] + "/"
			allMatch := true
			for _, f := range fileEntries {
				norm := strings.ReplaceAll(f.Name, "\\", "/")
				if !strings.HasPrefix(norm, cand) {
					allMatch = false
					break
				}
			}
			if allMatch {
				commonPrefix = cand
			}
		}
	}

	cleanDest := filepath.Clean(destDir)
	for _, f := range zr.File {
		norm := strings.ReplaceAll(f.Name, "\\", "/")
		if commonPrefix != "" {
			norm = strings.TrimPrefix(norm, commonPrefix)
		}
		norm = strings.Trim(norm, "/")
		if norm == "" {
			continue
		}
		relPath := filepath.FromSlash(norm)
		targetPath := filepath.Join(cleanDest, relPath)
		if !strings.HasPrefix(filepath.Clean(targetPath), cleanDest+string(filepath.Separator)) {
			continue
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return err
			}
			continue
		}
		if filepath.Dir(targetPath) == cleanDest && strings.HasSuffix(strings.ToLower(filepath.Base(targetPath)), ".ps1") {
			if fileExists(targetPath) {
				continue
			}
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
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

func copyPathRecursive(src, dst string) error {
	st, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, st.Mode())
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := copyPathRecursive(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
