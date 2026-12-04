package backend

import (
	"context"
	"fmt"

	wails "github.com/wailsapp/wails/v2/pkg/runtime"
)

const Version = "1.6.0-st.20"

// App — главный объект приложения.
// Wails привязывает его методы к frontend через Bind().
type App struct {
	ctx    context.Context
	bridge *Bridge
	store  *Store
}

// NewApp создаёт App. Вызывается из main() до wails.Run().
func NewApp() *App {
	return &App{
		store: NewStore(),
	}
}

// ═══════════════════════════════════════════════════
// WAILS LIFECYCLE
// ═══════════════════════════════════════════════════

// Startup вызывается Wails после создания webview.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	a.ensureZapretTesterInit()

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
	if a.bridge != nil {
		a.bridge.Disconnect()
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
	settings := a.store.LoadSettings()
	settings.AutoStart = v
	a.store.SaveSettings(settings)
	return setAutoStart(v)
}

func (a *App) GetObfsMode() string {
	return a.store.LoadSettings().ObfsMode
}

func (a *App) SetObfsMode(mode string) error {
	settings := a.store.LoadSettings()
	settings.ObfsMode = mode
	return a.store.SaveSettings(settings)
}

func (a *App) GetObfsAccepted() bool {
	return a.store.LoadSettings().ObfsAccepted
}

func (a *App) SetObfsAccepted(v bool) error {
	settings := a.store.LoadSettings()
	settings.ObfsAccepted = v
	return a.store.SaveSettings(settings)
}

// ═══════════════════════════════════════════════════
// ZAPRET (EXTERNAL)
// ═══════════════════════════════════════════════════

func (a *App) ensureZapretTesterInit() {
	if a.store != nil {
		zapretTester.initCachePath(a.store.Dir())
	}
}

func (a *App) GetZapretInfo() ZapretInfo {
	a.ensureZapretTesterInit()
	s := a.store.LoadSettings()
	return DiscoverZapret(s.ZapretDir, s.ZapretStrategy)
}

func (a *App) CheckZapretUpdate() ZapretInfo {
	a.ensureZapretTesterInit()
	s := a.store.LoadSettings()
	return CheckZapretUpdate(s.ZapretDir, s.ZapretStrategy)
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
	s := a.store.LoadSettings()
	s.ZapretDir = customDir
	s.ZapretStrategy = strategy
	err := a.store.SaveSettings(s)
	return DiscoverZapret(s.ZapretDir, s.ZapretStrategy), err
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
