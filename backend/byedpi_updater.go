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
