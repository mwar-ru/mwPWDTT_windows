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

// RecommendedZapretVersion — версия Flowseal/zapret-discord-youtube, под которую протестирован парсер и запуск.
const RecommendedZapretVersion = "1.10.4"

const (
	zapretGithubReleaseAPI = "https://api.github.com/repos/Flowseal/zapret-discord-youtube/releases/latest"
	zapretRawVersionURL    = "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/main/.service/version.txt"
	zapretZipPrefix        = "zapret-discord-youtube-"
	zapretRequiredBat      = "general (ALT).bat"
	zapretVersionFileName  = "zapret.version"
)

// readInstalledZapretVersion читает zapret.version (совместимо с пользовательским .ps1 скриптом)
// или берёт LOCAL_VERSION из service.bat.
func readInstalledZapretVersion(dir string) string {
	if dir == "" {
		return ""
	}
	verFile := filepath.Join(dir, zapretVersionFileName)
	if raw, err := os.ReadFile(verFile); err == nil {
		v := strings.TrimSpace(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"))
		if v != "" {
			return v
		}
	}

	svcFile := filepath.Join(dir, "service.bat")
	if raw, err := os.ReadFile(svcFile); err == nil {
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		for _, line := range strings.Split(text, "\n") {
			tl := strings.TrimSpace(line)
			lower := strings.ToLower(tl)
			if idx := strings.Index(lower, "local_version="); idx != -1 {
				val := tl[idx+len("local_version="):]
				val = strings.Trim(val, "\"' \t")
				if val != "" {
					return val
				}
			}
		}
	}
	return ""
}

func normalizeZapretVer(v string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(v), "v"))
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
	Size               int64  `json:"size"`
}

type githubLatestRelease struct {
	TagName string               `json:"tag_name"`
	Assets  []githubReleaseAsset `json:"assets"`
}

func fetchZapretLatestRelease(apiURL string) (*githubLatestRelease, error) {
	if apiURL == "" {
		apiURL = zapretGithubReleaseAPI
	}
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Zapret-Updater")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API вернул статус %d", resp.StatusCode)
	}

	var rel githubLatestRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	rel.TagName = strings.TrimSpace(rel.TagName)
	if rel.TagName == "" {
		return nil, fmt.Errorf("пустой tag_name в ответе GitHub")
	}
	return &rel, nil
}

func fetchZapretLatestVersionTag() (string, error) {
	rel, err := fetchZapretLatestRelease(zapretGithubReleaseAPI)
	if err == nil && rel.TagName != "" {
		return rel.TagName, nil
	}

	client := &http.Client{Timeout: 10 * time.Second}
	req, reqErr := http.NewRequest(http.MethodGet, zapretRawVersionURL, nil)
	if reqErr != nil {
		if err != nil {
			return "", err
		}
		return "", reqErr
	}
	req.Header.Set("User-Agent", "Zapret-Updater")
	req.Header.Set("Cache-Control", "no-cache")
	resp, doErr := client.Do(req)
	if doErr != nil {
		if err != nil {
			return "", err
		}
		return "", doErr
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("статус %d при проверке version.txt", resp.StatusCode)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 256))
	if readErr != nil {
		return "", readErr
	}
	tag := strings.TrimSpace(string(body))
	if tag == "" {
		return "", fmt.Errorf("не удалось определить последнюю версию Zapret")
	}
	return tag, nil
}

// CheckZapretUpdate возвращает DiscoverZapret с заполненными LatestVersion и UpdateAvailable.
func CheckZapretUpdate(customDir, preferredStrategy string) ZapretInfo {
	info := DiscoverZapret(customDir, preferredStrategy)
	latest, err := fetchZapretLatestVersionTag()
	if err != nil {
		info.UpdateError = err.Error()
		return info
	}
	info.LatestVersion = latest
	if info.Found && latest != "" {
		info.UpdateAvailable = info.InstalledVersion == "" || normalizeZapretVer(info.InstalledVersion) != normalizeZapretVer(latest)
	}
	return info
}

// UpdateZapretDir обновляет папку Zapret по тому же алгоритму, что и пользовательский .ps1 скрипт.
func UpdateZapretDir(customDir, preferredStrategy string, apiURL string, logf func(level, msg string)) (ZapretInfo, error) {
	info := DiscoverZapret(customDir, preferredStrategy)
	root := strings.TrimSpace(info.ResolvedDir)
	if root == "" {
		return info, fmt.Errorf("папка Zapret не задана")
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return info, fmt.Errorf("папка Zapret не найдена: %s", root)
	}

	if logf != nil {
		logf("INFO", "[Zapret] Проверка последнего релиза Flowseal/zapret-discord-youtube...")
	}

	rel, err := fetchZapretLatestRelease(apiURL)
	if err != nil {
		return info, fmt.Errorf("проверка релиза Zapret: %w", err)
	}
	latestVersion := rel.TagName
	expectedZipName := zapretZipPrefix + latestVersion + ".zip"

	var asset *githubReleaseAsset
	for i := range rel.Assets {
		if strings.EqualFold(rel.Assets[i].Name, expectedZipName) {
			asset = &rel.Assets[i]
			break
		}
	}
	if asset == nil {
		for i := range rel.Assets {
			lower := strings.ToLower(rel.Assets[i].Name)
			if strings.HasPrefix(lower, zapretZipPrefix) && strings.HasSuffix(lower, ".zip") {
				asset = &rel.Assets[i]
				break
			}
		}
	}
	if asset == nil {
		return info, fmt.Errorf("в релизе %s не найден архив %s", latestVersion, expectedZipName)
	}

	tempRoot, err := os.MkdirTemp("", "ZapretUpdate_*")
	if err != nil {
		return info, fmt.Errorf("создание временной папки: %w", err)
	}
	defer os.RemoveAll(tempRoot)

	zipPath := filepath.Join(tempRoot, "update.zip")
	extractPath := filepath.Join(tempRoot, "extracted")

	if logf != nil {
		logf("INFO", fmt.Sprintf("[Zapret] Скачивание %s (%s)...", asset.Name, latestVersion))
	}
	if err := downloadZapretArchive(asset.BrowserDownloadURL, zipPath); err != nil {
		return info, fmt.Errorf("скачивание архива Zapret: %w", err)
	}

	if strings.HasPrefix(strings.ToLower(asset.Digest), "sha256:") {
		expectedHash := strings.ToLower(strings.TrimSpace(asset.Digest[7:]))
		actualHash, err := fileSHA256Hex(zipPath)
		if err != nil {
			return info, fmt.Errorf("вычисление SHA256: %w", err)
		}
		if actualHash != expectedHash {
			return info, fmt.Errorf("ошибка SHA256! Архив повреждён (ожидался %s, получен %s)", expectedHash, actualHash)
		}
		if logf != nil {
			logf("INFO", "[Zapret] SHA256 архива совпадает")
		}
	}

	if err := extractZipArchive(zipPath, extractPath); err != nil {
		return info, fmt.Errorf("распаковка архива: %w", err)
	}

	sourcePath := extractPath
	if topItems, err := os.ReadDir(extractPath); err == nil && len(topItems) == 1 && topItems[0].IsDir() {
		sourcePath = filepath.Join(extractPath, topItems[0].Name())
	}

	if !fileExists(filepath.Join(sourcePath, zapretRequiredBat)) {
		return info, fmt.Errorf("в архиве не найден %s. Обновление отменено", zapretRequiredBat)
	}

	zapret.Stop()

	backupPath := filepath.Join(filepath.Dir(root), "zapret_backup")
	_ = os.RemoveAll(backupPath)
	if err := os.MkdirAll(backupPath, 0o755); err != nil {
		return info, fmt.Errorf("создание резервной копии %s: %w", backupPath, err)
	}

	var selfExeName string
	if exe, err := os.Executable(); err == nil {
		if strings.EqualFold(filepath.Clean(filepath.Dir(exe)), filepath.Clean(root)) {
			selfExeName = strings.ToLower(filepath.Base(exe))
		}
	}

	isProtectedRootFile := func(name string) bool {
		lower := strings.ToLower(name)
		if lower == strings.ToLower(zapretVersionFileName) || strings.HasSuffix(lower, ".ps1") {
			return true
		}
		return selfExeName != "" && lower == selfExeName
	}

	currentItems, err := os.ReadDir(root)
	if err != nil {
		return info, fmt.Errorf("чтение папки Zapret: %w", err)
	}

	for _, item := range currentItems {
		if isProtectedRootFile(item.Name()) {
			continue
		}
		src := filepath.Join(root, item.Name())
		dst := filepath.Join(backupPath, item.Name())
		if err := copyPathRecursive(src, dst); err != nil {
			return info, fmt.Errorf("резервное копирование %s: %w", item.Name(), err)
		}
		if err := os.RemoveAll(src); err != nil {
			return info, fmt.Errorf("очистка старого файла %s: %w", item.Name(), err)
		}
	}

	rollbackFromBackup := func() {
		if items, err := os.ReadDir(root); err == nil {
			for _, it := range items {
				if !isProtectedRootFile(it.Name()) {
					_ = os.RemoveAll(filepath.Join(root, it.Name()))
				}
			}
		}
		if bItems, err := os.ReadDir(backupPath); err == nil {
			for _, it := range bItems {
				src := filepath.Join(backupPath, it.Name())
				dst := filepath.Join(root, it.Name())
				if err := os.Rename(src, dst); err != nil {
					_ = copyPathRecursive(src, dst)
				}
			}
		}
	}

	newItems, err := os.ReadDir(sourcePath)
	if err != nil {
		rollbackFromBackup()
		return info, fmt.Errorf("чтение распакованного архива: %w", err)
	}

	for _, item := range newItems {
		if isProtectedRootFile(item.Name()) {
			continue
		}
		src := filepath.Join(sourcePath, item.Name())
		dst := filepath.Join(root, item.Name())
		if err := copyPathRecursive(src, dst); err != nil {
			rollbackFromBackup()
			return info, fmt.Errorf("установка %s: %w (выполнен откат)", item.Name(), err)
		}
	}

	for _, relPreserved := range []string{
		filepath.Join("lists", "list-general-user.txt"),
		filepath.Join("lists", "list-exclude-user.txt"),
		filepath.Join("lists", "ipset-exclude-user.txt"),
		filepath.Join("utils", "game_filter.enabled"),
	} {
		bakFile := filepath.Join(backupPath, relPreserved)
		dstFile := filepath.Join(root, relPreserved)
		if fileExists(bakFile) && !fileExists(dstFile) {
			_ = copyPathRecursive(bakFile, dstFile)
		}
	}

	if !fileExists(filepath.Join(root, zapretRequiredBat)) {
		rollbackFromBackup()
		return info, fmt.Errorf("после установки не найден %s (выполнен откат)", zapretRequiredBat)
	}

	verFile := filepath.Join(root, zapretVersionFileName)
	if err := os.WriteFile(verFile, []byte(latestVersion+"\r\n"), 0o644); err != nil {
		return info, fmt.Errorf("запись %s: %w", zapretVersionFileName, err)
	}

	if logf != nil {
		logf("INFO", fmt.Sprintf("[Zapret] Обновление успешно установлено: %s", latestVersion))
	}

	updated := DiscoverZapret(customDir, preferredStrategy)
	updated.LatestVersion = latestVersion
	updated.UpdateAvailable = false
	return updated, nil
}

func downloadZapretArchive(url, destPath string) error {
	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Zapret-Updater")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d при скачивании архива", resp.StatusCode)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if resp.ContentLength > 0 && written != resp.ContentLength {
		return fmt.Errorf("скачан не весь архив (%d из %d байт)", written, resp.ContentLength)
	}
	return nil
}

func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return strings.ToLower(hex.EncodeToString(h.Sum(nil))), nil
}

func extractZipArchive(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	cleanDest := filepath.Clean(destDir)
	if err := os.MkdirAll(cleanDest, 0o755); err != nil {
		return err
	}

	for _, f := range r.File {
		target := filepath.Join(cleanDest, f.Name)
		if !strings.HasPrefix(filepath.Clean(target), cleanDest+string(filepath.Separator)) && filepath.Clean(target) != cleanDest {
			return fmt.Errorf("небезопасный путь в архиве: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func copyPathRecursive(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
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
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
