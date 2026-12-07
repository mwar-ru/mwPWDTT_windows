package backend

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	wails "github.com/wailsapp/wails/v2/pkg/runtime"
)

const Version = "1.6.0-st.28"

// App — главный объект приложения.
// Wails привязывает его методы к frontend через Bind().
type App struct {
	ctx                  context.Context
	bridge               *Bridge
	store                *Store
	postUpdateMu         sync.Mutex
	postUpdateDetected   bool
	postUpdatePending    bool
	postUpdateCachedBody string
}

// NewApp создаёт App. Вызывается из main() до wails.Run().
func NewApp() *App {
	return &App{
		store: NewStore(),
	}
}

func normalizeListSortMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "default", "alpha", "test":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return ""
	}
}

func (a *App) ensurePostUpdateChecked() {
	if a == nil || a.store == nil {
		return
	}
	a.postUpdateMu.Lock()
	defer a.postUpdateMu.Unlock()
	if a.postUpdateDetected {
		return
	}
	a.postUpdateDetected = true

	var show bool
	var cachedBody string
	_ = a.store.UpdateSettings(func(s *AppSettings) {
		prevVer := strings.TrimPrefix(strings.TrimSpace(s.LastRunningVersion), "v")
		curVer := strings.TrimPrefix(strings.TrimSpace(Version), "v")
		if s.PostUpdateShowNotes || (prevVer != "" && prevVer != curVer) {
			show = true
			cachedBody = strings.TrimSpace(s.PostUpdateNotesBody)
		}
		s.PostUpdateShowNotes = false
		s.PostUpdateNotesBody = ""
		s.LastRunningVersion = Version
	})

	if show {
		a.postUpdatePending = true
		a.postUpdateCachedBody = cachedBody
	}
}

// IsPostUpdateLaunch returns true if the current process launch immediately follows an app update.
func (a *App) IsPostUpdateLaunch() bool {
	a.ensurePostUpdateChecked()
	a.postUpdateMu.Lock()
	defer a.postUpdateMu.Unlock()
	return a.postUpdatePending
}

// GetPostUpdateNotice returns the release notes for the just-installed version if this launch
// immediately followed an update, so the frontend can automatically open the UpdateModal.
func (a *App) GetPostUpdateNotice() *UpdateInfo {
	a.ensurePostUpdateChecked()
	a.postUpdateMu.Lock()
	pending := a.postUpdatePending
	body := a.postUpdateCachedBody
	a.postUpdateMu.Unlock()
	if !pending {
		return nil
	}
	if body == "" {
		body = ResolveCurrentReleaseNotes(Version)
	}
	tag := "v" + strings.TrimPrefix(strings.TrimSpace(Version), "v")
	return &UpdateInfo{
		Available: false,
		Version:   Version,
		URL:       fmt.Sprintf("https://github.com/mwar-ru/mwPWDTT_windows/releases/tag/%s", tag),
		Body:      body,
	}
}

// DismissPostUpdateNotice clears the in-memory post-update notice flag after the modal has been shown.
func (a *App) DismissPostUpdateNotice() {
	a.postUpdateMu.Lock()
	a.postUpdatePending = false
	a.postUpdateMu.Unlock()
}

// ═══════════════════════════════════════════════════
// WAILS LIFECYCLE
// ═══════════════════════════════════════════════════

// Startup вызывается Wails после создания webview.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	a.ensurePostUpdateChecked()
	a.ensureZapretTesterInit()
	a.ensureByeDPITesterInit()

	if a.store != nil {
		// Crash recovery: restore Windows System Proxy if a previous ByeDPI session exited abnormally
		disableWindowsSystemProxy(a.store.Dir())
	}

	settings := a.store.LoadSettings()
	InitTrayStateFromSettings(settings)
	a.bridge = NewBridge(ctx, a.store, a.onBridgeEvent)

	if settings.ProxyMode {
		go func(port int) {
			_ = wg.SyncProxyStandby(true, port)
		}(settings.ProxyPort)
	}

	if settings.AutoStart {
		// Run schtasks registration asynchronously so it never blocks window/tray startup
		go func() {
			_ = setAutoStart(true)
		}()
	}

	// Уборка маршрутов, оставшихся от краша прошлого запуска
	go CleanupStaleExcludeRoutes(func(msg string) {
		a.onBridgeEvent("log", "INFO", "[WG] "+msg)
	})
}

// Shutdown вызывается Wails при закрытии приложения.
func (a *App) Shutdown(ctx context.Context) {
	zapretTester.stop()
	byedpiTester.stop()
	if a.bridge != nil {
		a.bridge.Disconnect()
	}
	if a.store != nil {
		disableWindowsSystemProxy(a.store.Dir())
	}
	wg.StopProxyServer()
}

// ═══════════════════════════════════════════════════
// WAILS BINDINGS
// ═══════════════════════════════════════════════════

func (a *App) Connect(params ConnectParams) error {
	return a.bridge.Connect(params)
}

func (a *App) SyncProxyStandby(enabled bool, port int) error {
	return wg.SyncProxyStandby(enabled, port)
}

func (a *App) Disconnect() {
	a.bridge.Disconnect()
}

func (a *App) IsRunning() bool {
	return a.bridge.IsRunning()
}

func (a *App) GetVersion() string {
	return Version
}

// ═══════════════════════════════════════════════════
// PROFILES
// ═══════════════════════════════════════════════════

func (a *App) GetProfile(name string) (*ProfileData, error) {
	return a.store.LoadProfile(name)
}

func (a *App) SaveProfile(name string, p ProfileData) error {
	return a.store.SaveProfile(name, p)
}

func (a *App) DeleteProfile(name string) error {
	return a.store.DeleteProfile(name)
}

func (a *App) ListProfiles() map[string]ProfileData {
	return a.store.ListProfiles()
}

// ═══════════════════════════════════════════════════
// SETTINGS
// ═══════════════════════════════════════════════════

func (a *App) GetAutoStart() bool {
	return a.store.LoadSettings().AutoStart
}

func (a *App) SetAutoStart(v bool) error {
	_ = a.store.UpdateSettings(func(settings *AppSettings) {
		settings.AutoStart = v
	})
	return setAutoStart(v)
}

func (a *App) GetObfsMode() string {
	return a.store.LoadSettings().ObfsMode
}

func (a *App) SetObfsMode(mode string) error {
	return a.store.UpdateSettings(func(settings *AppSettings) {
		settings.ObfsMode = mode
	})
}

func (a *App) GetObfsAccepted() bool {
	return a.store.LoadSettings().ObfsAccepted
}

func (a *App) SetObfsAccepted(v bool) error {
	return a.store.UpdateSettings(func(settings *AppSettings) {
		settings.ObfsAccepted = v
	})
}

// ═══════════════════════════════════════════════════
// ZAPRET (EXTERNAL)
// ═══════════════════════════════════════════════════

func (a *App) ensureZapretTesterInit() {
	if a.store != nil {
		zapretTester.initStore(a.store)
	}
}

func (a *App) GetZapretInfo() ZapretInfo {
	a.ensureZapretTesterInit()
	s := a.store.LoadSettings()
	info := DiscoverZapret(s.ZapretDir, s.ZapretStrategy)
	info.StrategySort = normalizeListSortMode(s.ZapretStrategySort)
	info.SpeedTestTopN = normalizeSpeedTestTopN(s.ZapretSpeedTestTopN)
	return info
}

func (a *App) CheckZapretUpdate() ZapretInfo {
	a.ensureZapretTesterInit()
	s := a.store.LoadSettings()
	info := CheckZapretUpdate(s.ZapretDir, s.ZapretStrategy)
	info.StrategySort = normalizeListSortMode(s.ZapretStrategySort)
	info.SpeedTestTopN = normalizeSpeedTestTopN(s.ZapretSpeedTestTopN)
	return info
}

func (a *App) UpdateZapret() (ZapretInfo, error) {
	return a.InstallZapretVersion("")
}

func (a *App) InstallZapretVersion(targetVersion string) (ZapretInfo, error) {
	a.ensureZapretTesterInit()
	s := a.store.LoadSettings()
	wasZapret := a.bridge != nil && a.bridge.IsZapretActive()
	var lastParams ConnectParams
	if a.bridge != nil {
		lastParams = a.bridge.LastParams()
	}
	if wasZapret {
		a.bridge.Disconnect()
	}

	info, err := UpdateZapretDir(s.ZapretDir, s.ZapretStrategy, targetVersion, func(level, msg string) {
		a.onBridgeEvent("log", level, msg)
	})
	info.StrategySort = normalizeListSortMode(s.ZapretStrategySort)
	info.SpeedTestTopN = normalizeSpeedTestTopN(s.ZapretSpeedTestTopN)
	if err != nil {
		return info, err
	}

	if wasZapret && a.bridge != nil {
		lastParams.Mode = "zapret"
		lastParams.ZapretDir = s.ZapretDir
		if s.ZapretStrategy != "" {
			lastParams.ZapretStrategy = s.ZapretStrategy
		}
		_ = a.bridge.Connect(lastParams)
	}
	return info, nil
}

func (a *App) OpenZapretReleasesPage() {
	if a.ctx != nil {
		wails.BrowserOpenURL(a.ctx, ZapretReleasesPageURL)
	}
}

func (a *App) GetZapretTestSummaries() map[string]ZapretStrategySummary {
	a.ensureZapretTesterInit()
	return zapretTester.getSummaries()
}

func (a *App) GetZapretTestReports() map[string]ZapretStrategyTestReport {
	a.ensureZapretTesterInit()
	return zapretTester.getReports()
}

func (a *App) TestZapretStrategy(strategy string) (ZapretStrategyTestReport, error) {
	a.ensureZapretTesterInit()
	s := a.store.LoadSettings()
	info := DiscoverZapret(s.ZapretDir, strategy)
	chosen := pickZapretStrategy(info.Strategies, strategy)
	reps, err := executeZapretTests(a, []string{chosen})
	if err != nil {
		return ZapretStrategyTestReport{Strategy: chosen, Error: err.Error()}, err
	}
	if len(reps) > 0 {
		return reps[0], nil
	}
	return ZapretStrategyTestReport{Strategy: chosen}, nil
}

func (a *App) TestAllZapretStrategies() ([]ZapretStrategyTestReport, error) {
	a.ensureZapretTesterInit()
	s := a.store.LoadSettings()
	info := DiscoverZapret(s.ZapretDir, s.ZapretStrategy)
	if !info.Found || len(info.Strategies) == 0 {
		return nil, fmt.Errorf("папка Zapret или .bat стратегии не найдены")
	}
	return executeZapretTests(a, info.Strategies)
}

func (a *App) StopZapretTests() {
	zapretTester.stop()
}

func (a *App) SetZapretConfig(customDir, strategy string) (ZapretInfo, error) {
	a.ensureZapretTesterInit()
	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		st.ZapretDir = customDir
		st.ZapretStrategy = strategy
		s = *st
	})
	info := DiscoverZapret(s.ZapretDir, s.ZapretStrategy)
	info.StrategySort = normalizeListSortMode(s.ZapretStrategySort)
	info.SpeedTestTopN = normalizeSpeedTestTopN(s.ZapretSpeedTestTopN)
	if err != nil {
		return info, err
	}
	if a.bridge != nil && a.bridge.IsZapretActive() {
		if reloadErr := a.bridge.ReloadZapret(s.ZapretDir, s.ZapretStrategy); reloadErr != nil {
			return info, reloadErr
		}
	}
	return info, nil
}

func (a *App) SetZapretStrategySort(sortMode string) (ZapretInfo, error) {
	a.ensureZapretTesterInit()
	norm := normalizeListSortMode(sortMode)
	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		st.ZapretStrategySort = norm
		s = *st
	})
	info := DiscoverZapret(s.ZapretDir, s.ZapretStrategy)
	info.StrategySort = norm
	info.SpeedTestTopN = normalizeSpeedTestTopN(s.ZapretSpeedTestTopN)
	return info, err
}

func (a *App) SetZapretSpeedTestTopN(topN int) (ZapretInfo, error) {
	a.ensureZapretTesterInit()
	norm := normalizeSpeedTestTopN(topN)
	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		st.ZapretSpeedTestTopN = norm
		s = *st
	})
	info := DiscoverZapret(s.ZapretDir, s.ZapretStrategy)
	info.StrategySort = normalizeListSortMode(s.ZapretStrategySort)
	info.SpeedTestTopN = norm
	return info, err
}

func (a *App) PickZapretDirDialog() (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	s := a.store.LoadSettings()
	info := DiscoverZapret(s.ZapretDir, s.ZapretStrategy)
	return wails.OpenDirectoryDialog(a.ctx, wails.OpenDialogOptions{
		Title:            "Выберите папку zapret-discord-youtube (где лежат general*.bat и папка bin)",
		DefaultDirectory: info.ResolvedDir,
	})
}

// ═══════════════════════════════════════════════════
// BYEDPI (EXTERNAL ciadpi.exe)
// ═══════════════════════════════════════════════════

func (a *App) ensureByeDPITesterInit() {
	if a.store != nil {
		byedpiTester.initStore(a.store)
	}
}

func (a *App) GetByeDPIInfo() ByeDPIInfo {
	a.ensureByeDPITesterInit()
	s := a.store.LoadSettings()
	return DiscoverByeDPI(s)
}

func (a *App) CheckByeDPIUpdate() ByeDPIInfo {
	a.ensureByeDPITesterInit()
	s := a.store.LoadSettings()
	return CheckByeDPIUpdate(s)
}

func (a *App) UpdateByeDPI() (ByeDPIInfo, error) {
	return a.InstallByeDPIVersion("")
}

func (a *App) InstallByeDPIVersion(targetVersion string) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	s := a.store.LoadSettings()
	wasByeDPI := a.bridge != nil && a.bridge.IsByeDPIActive()
	var lastParams ConnectParams
	if a.bridge != nil {
		lastParams = a.bridge.LastParams()
	}
	if wasByeDPI {
		a.bridge.Disconnect()
	}

	info, err := UpdateByeDPIDir(s, targetVersion, func(level, msg string) {
		a.onBridgeEvent("log", level, msg)
	})
	if err != nil {
		return info, err
	}

	if wasByeDPI && a.bridge != nil {
		lastParams.Mode = "byedpi"
		_ = a.bridge.Connect(lastParams)
	}
	return info, nil
}

func (a *App) OpenByeDPIReleasesPage() {
	if a.ctx != nil {
		wails.BrowserOpenURL(a.ctx, ByeDPIReleasesPageURL)
	}
}

func (a *App) SetByeDPIConfig(customDir, strategy, sni string, systemProxy bool) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	cleanDir := strings.TrimSpace(customDir)
	cleanStrat := strings.TrimSpace(strategy)
	cleanSNI := strings.TrimSpace(strings.Trim(sni, "\"'"))
	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		st.ByeDPIDir = cleanDir
		if cleanStrat != "" {
			st.ByeDPIStrategy = cleanStrat
		}
		if cleanSNI != "" {
			st.ByeDPISNI = normalizeByeDPISNI(cleanSNI)
		} else if strings.TrimSpace(st.ByeDPISNI) == "" {
			st.ByeDPISNI = DefaultByeDPISNI
		}
		sysProxy := systemProxy
		st.ByeDPISystemProxy = &sysProxy
		s = *st
	})
	info := DiscoverByeDPI(s)
	if err != nil {
		return info, err
	}
	if a.bridge != nil && a.bridge.IsByeDPIActive() {
		if reloadErr := a.bridge.ReloadByeDPI(s); reloadErr != nil {
			return info, reloadErr
		}
	}
	return info, nil
}

func (a *App) SaveByeDPICustomStrategy(id, name, args string) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	name = strings.TrimSpace(name)
	args = strings.TrimSpace(args)
	if args == "" {
		return a.GetByeDPIInfo(), fmt.Errorf("аргументы стратегии не могут быть пустыми")
	}
	if name == "" {
		name = "Своя стратегия"
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = fmt.Sprintf("custom_%d", time.Now().UnixMilli())
	}

	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		updated := false
		for i := range st.ByeDPICustomStrategies {
			if st.ByeDPICustomStrategies[i].ID == id {
				st.ByeDPICustomStrategies[i].Name = name
				st.ByeDPICustomStrategies[i].Args = args
				updated = true
				break
			}
		}
		if !updated {
			st.ByeDPICustomStrategies = append([]ByeDPICustomStrategy{{
				ID:   id,
				Name: name,
				Args: args,
			}}, st.ByeDPICustomStrategies...)
		}
		st.ByeDPIStrategy = id
		s = *st
	})
	info := DiscoverByeDPI(s)
	if err != nil {
		return info, err
	}
	if a.bridge != nil && a.bridge.IsByeDPIActive() {
		if reloadErr := a.bridge.ReloadByeDPI(s); reloadErr != nil {
			return info, reloadErr
		}
	}
	return info, nil
}

func (a *App) DeleteByeDPICustomStrategy(id string) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	id = strings.TrimSpace(id)
	var s AppSettings
	wasSelected := false
	err := a.store.UpdateSettings(func(st *AppSettings) {
		var filtered []ByeDPICustomStrategy
		for _, c := range st.ByeDPICustomStrategies {
			if c.ID != id {
				filtered = append(filtered, c)
			}
		}
		st.ByeDPICustomStrategies = filtered
		wasSelected = st.ByeDPIStrategy == id
		if wasSelected {
			st.ByeDPIStrategy = DefaultByeDPIStrategyID
		}
		s = *st
	})
	info := DiscoverByeDPI(s)
	if err != nil {
		return info, err
	}
	if wasSelected && a.bridge != nil && a.bridge.IsByeDPIActive() {
		if reloadErr := a.bridge.ReloadByeDPI(s); reloadErr != nil {
			return info, reloadErr
		}
	}
	return info, nil
}

func (a *App) AddByeDPISNI(sni string) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	sni = strings.TrimSpace(strings.Trim(sni, "\"'"))
	if sni == "" {
		return a.GetByeDPIInfo(), fmt.Errorf("SNI не может быть пустым")
	}

	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		if len(st.ByeDPIRemovedSNIs) > 0 {
			var keepRemoved []string
			for _, rem := range st.ByeDPIRemovedSNIs {
				if !strings.EqualFold(strings.TrimSpace(rem), sni) {
					keepRemoved = append(keepRemoved, rem)
				}
			}
			st.ByeDPIRemovedSNIs = keepRemoved
		}

		inDefaults := false
		for _, def := range defaultByeDPISNIPresets {
			if strings.EqualFold(def, sni) {
				inDefaults = true
				break
			}
		}
		if !inDefaults {
			inCustom := false
			for _, cu := range st.ByeDPICustomSNIs {
				if strings.EqualFold(strings.TrimSpace(cu), sni) {
					inCustom = true
					break
				}
			}
			if !inCustom {
				st.ByeDPICustomSNIs = append(st.ByeDPICustomSNIs, sni)
			}
		}

		st.ByeDPISNI = sni
		s = *st
	})
	info := DiscoverByeDPI(s)
	if err != nil {
		return info, err
	}
	if a.bridge != nil && a.bridge.IsByeDPIActive() {
		if reloadErr := a.bridge.ReloadByeDPI(s); reloadErr != nil {
			return info, reloadErr
		}
	}
	return info, nil
}

func (a *App) DeleteByeDPISNI(sni string) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	sni = strings.TrimSpace(strings.Trim(sni, "\"'"))
	if sni == "" {
		return a.GetByeDPIInfo(), nil
	}

	var s AppSettings
	sniChanged := false
	err := a.store.UpdateSettings(func(st *AppSettings) {
		var keepCustom []string
		for _, cu := range st.ByeDPICustomSNIs {
			if !strings.EqualFold(strings.TrimSpace(cu), sni) {
				keepCustom = append(keepCustom, cu)
			}
		}
		st.ByeDPICustomSNIs = keepCustom

		isDefault := false
		for _, def := range defaultByeDPISNIPresets {
			if strings.EqualFold(def, sni) {
				isDefault = true
				break
			}
		}
		if isDefault {
			alreadyRemoved := false
			for _, rem := range st.ByeDPIRemovedSNIs {
				if strings.EqualFold(strings.TrimSpace(rem), sni) {
					alreadyRemoved = true
					break
				}
			}
			if !alreadyRemoved {
				st.ByeDPIRemovedSNIs = append(st.ByeDPIRemovedSNIs, sni)
			}
		}

		if strings.EqualFold(strings.TrimSpace(st.ByeDPISNI), sni) {
			sniChanged = true
			st.ByeDPISNI = ""
			remaining := buildByeDPISNIList(*st)
			if len(remaining) > 0 {
				st.ByeDPISNI = remaining[0]
			} else {
				st.ByeDPISNI = DefaultByeDPISNI
			}
		}
		s = *st
	})
	info := DiscoverByeDPI(s)
	if err != nil {
		return info, err
	}
	if sniChanged && a.bridge != nil && a.bridge.IsByeDPIActive() {
		if reloadErr := a.bridge.ReloadByeDPI(s); reloadErr != nil {
			return info, reloadErr
		}
	}
	return info, nil
}

func (a *App) SyncByeDPIWithByeByeDPI() (ByeDPISyncResult, error) {
	a.ensureByeDPITesterInit()
	base := a.store.LoadSettings()
	res, err := SyncByeDPIFromGitHub(&base, func(level, msg string) {
		a.onBridgeEvent("log", level, msg)
	})
	if err != nil {
		return res, err
	}
	var merged AppSettings
	saveErr := a.store.UpdateSettings(func(st *AppSettings) {
		st.ByeDPISyncedStrategies = base.ByeDPISyncedStrategies
		st.ByeDPICustomSNIs = base.ByeDPICustomSNIs
		st.ByeDPIRemovedSNIs = base.ByeDPIRemovedSNIs
		merged = *st
	})
	if saveErr != nil {
		return res, saveErr
	}
	res.Info = DiscoverByeDPI(merged)
	return res, nil
}

func (a *App) PickByeDPIDirDialog() (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	s := a.store.LoadSettings()
	info := DiscoverByeDPI(s)
	return wails.OpenDirectoryDialog(a.ctx, wails.OpenDialogOptions{
		Title:            "Выберите папку ByeDPI (где находится или будет установлен ciadpi.exe)",
		DefaultDirectory: info.ResolvedDir,
	})
}

func (a *App) SetByeDPIStrategySort(sortMode string) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	norm := normalizeListSortMode(sortMode)
	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		st.ByeDPIStrategySort = norm
		s = *st
	})
	return DiscoverByeDPI(s), err
}

func (a *App) SetByeDPISNISort(sortMode string) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	norm := normalizeListSortMode(sortMode)
	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		st.ByeDPISNISort = norm
		s = *st
	})
	return DiscoverByeDPI(s), err
}

func (a *App) SetByeDPISpeedTestTopN(topN int) (ByeDPIInfo, error) {
	a.ensureByeDPITesterInit()
	norm := normalizeSpeedTestTopN(topN)
	var s AppSettings
	err := a.store.UpdateSettings(func(st *AppSettings) {
		st.ByeDPISpeedTestTopN = norm
		s = *st
	})
	return DiscoverByeDPI(s), err
}

func (a *App) GetByeDPISNITestSummaries() map[string]ByeDPISNITestResult {
	a.ensureByeDPITesterInit()
	return byedpiTester.getSNISummaries()
}

func (a *App) GetByeDPITestSummaries() map[string]ZapretStrategySummary {
	a.ensureByeDPITesterInit()
	return byedpiTester.getSummaries()
}

func (a *App) GetByeDPITestReports() map[string]ZapretStrategyTestReport {
	a.ensureByeDPITesterInit()
	return byedpiTester.getReports()
}

func (a *App) TestByeDPIStrategy(strategyID string) (ZapretStrategyTestReport, error) {
	return a.TestByeDPIStrategyWithSNIs(strategyID, nil, false)
}

func (a *App) TestByeDPIStrategyWithSNIs(strategyID string, snis []string, forceSNI bool) (ZapretStrategyTestReport, error) {
	a.ensureByeDPITesterInit()
	s := a.store.LoadSettings()
	info := DiscoverByeDPI(s)
	chosen := pickByeDPIStrategy(info.Strategies, strategyID)
	reps, err := executeByeDPITests(a, []ByeDPIStrategyPreset{chosen}, snis, forceSNI)
	if err != nil {
		return ZapretStrategyTestReport{Strategy: chosen.ID, Error: err.Error()}, err
	}
	if len(reps) > 0 {
		return reps[0], nil
	}
	return ZapretStrategyTestReport{Strategy: chosen.ID}, nil
}

func (a *App) TestAllByeDPIStrategies() ([]ZapretStrategyTestReport, error) {
	return a.TestAllByeDPIStrategiesWithSNIs(nil)
}

func (a *App) TestAllByeDPIStrategiesWithSNIs(snis []string) ([]ZapretStrategyTestReport, error) {
	a.ensureByeDPITesterInit()
	s := a.store.LoadSettings()
	info := DiscoverByeDPI(s)
	if !info.Found || info.CiadpiPath == "" {
		return nil, fmt.Errorf("ciadpi.exe не найден — нажмите «Установить ByeDPI»")
	}
	return executeByeDPITests(a, info.Strategies, snis, false)
}

func (a *App) StopByeDPITests() {
	byedpiTester.stop()
}

func (a *App) CheckUpdate() *UpdateInfo {
	info, err := CheckUpdate(Version)
	if err != nil {
		return &UpdateInfo{Available: false, Error: err.Error()}
	}
	return info
}

// ═══════════════════════════════════════════════════
// INTERNAL
// ═══════════════════════════════════════════════════

func (a *App) onBridgeEvent(name string, args ...any) {
	if a.ctx != nil {
		wails.EventsEmit(a.ctx, name, args...)
	}
}
