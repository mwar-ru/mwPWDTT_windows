package backend

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"

	core "wg-turn-client"
)

// Bridge — мост между App.go и ядром.
type Bridge struct {
	ctx          context.Context
	store        *Store
	onEvent      func(name string, args ...any)
	mu           sync.Mutex
	core         *core.Core
	running      bool
	zapretActive bool
	byedpiActive bool
	lastParams   ConnectParams
	logFile      *LogFile // полный лог сессии
	session      uint64   // номер сессии; stale forwardEvents не должен трогать новую
}

func NewBridge(ctx context.Context, store *Store, onEvent func(string, ...any)) *Bridge {
	return &Bridge{ctx: ctx, store: store, onEvent: onEvent}
}

// Connect подключается к серверу (WDTT, Zapret или ByeDPI).
func (b *Bridge) Connect(params ConnectParams) error {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		log.Printf("[BRIDGE] Connect rejected: already running")
		return fmt.Errorf("already running")
	}
	isZapret := params.Mode == "zapret"
	isByeDPI := params.Mode == "byedpi"
	// Сразу помечаем как running чтобы заблокировать параллельные вызовы
	b.running = true
	b.zapretActive = isZapret
	b.byedpiActive = isByeDPI
	b.lastParams = params
	b.session++
	sessID := b.session
	b.mu.Unlock()

	if isZapret {
		byedpi.Stop()
		wg.DeactivateCustomDialer()
		if b.store != nil {
			disableWindowsSystemProxy(b.store.Dir())
		}
		return b.connectZapret(params, sessID)
	}
	if isByeDPI {
		zapret.Stop()
		return b.connectByeDPI(params, sessID)
	}

	// Гарантированно останавливаем winws.exe / ciadpi.exe при переключении на обычный WDTT сервер
	zapret.Stop()
	byedpi.Stop()
	wg.DeactivateCustomDialer()
	if b.store != nil {
		disableWindowsSystemProxy(b.store.Dir())
	}

	// resetRunning сбрасывает флаг при любой ошибке до запуска forwardEvents
	resetRunning := func() {
		b.mu.Lock()
		b.running = false
		b.zapretActive = false
		b.byedpiActive = false
		b.mu.Unlock()
	}

	hashes := params.Hashes
	if len(hashes) == 0 {
		resetRunning()
		return fmt.Errorf("нет хешей VK")
	}

	workers := params.Workers
	if workers <= 0 {
		workers = 24
	}

	deviceID := params.DeviceID
	if deviceID == "" {
		deviceID = "unknown"
	}

	cfg := core.Config{
		PeerAddr:    params.PeerAddr,
		Password:    params.Password,
		Hashes:      hashes,
		DeviceID:    deviceID,
		Workers:     workers,
		CaptchaMode: params.CaptchaMode,
		ObfsMode:    params.ObfsMode,
		Fingerprint: params.Fingerprint,
		TurnTCP:     params.TurnTCP,
	}

	wg.SetProxyMode(params.ProxyMode, params.ProxyPort)

	c := core.New(cfg)

	b.mu.Lock()
	b.core = c
	b.logFile = b.store.OpenLogFile()
	b.mu.Unlock()

	events, err := c.Start()
	if err != nil {
		log.Printf("[BRIDGE] core start failed: %v", err)
		c.Stop() // на всякий случай гасим контекст ядра
		b.mu.Lock()
		b.core = nil
		if b.logFile != nil {
			b.logFile.Close()
			b.logFile = nil
		}
		b.running = false
		b.zapretActive = false
		b.byedpiActive = false
		b.mu.Unlock()
		return fmt.Errorf("core start: %w", err)
	}

	go b.forwardEvents(events, sessID)
	return nil
}

func (b *Bridge) connectZapret(params ConnectParams, sessID uint64) error {
	settings := b.store.LoadSettings()
	zDir := strings.TrimSpace(params.ZapretDir)
	if zDir == "" {
		zDir = strings.TrimSpace(settings.ZapretDir)
	}
	zStrat := strings.TrimSpace(params.ZapretStrategy)
	if zStrat == "" {
		zStrat = strings.TrimSpace(settings.ZapretStrategy)
	}

	b.onEvent("state_changed", "connecting")

	if params.ProxyMode {
		port := normalizeProxyPort(params.ProxyPort)
		if err := wg.SyncProxyStandby(true, port); err != nil {
			b.onEvent("log", "WARN", fmt.Sprintf("[Zapret] Не удалось поднять SOCKS5 127.0.0.1:%d: %v", port, err))
		} else {
			b.onEvent("log", "INFO", fmt.Sprintf("[Zapret] SOCKS5 127.0.0.1:%d активен для mihomo (трафик через физический адаптер + Zapret)", port))
		}
	} else {
		wg.SetProxyMode(false, params.ProxyPort)
	}

	err := zapret.Start(zDir, zStrat, params.ProxyMode, func(level, msg string) {
		b.onEvent("log", level, msg)
	}, func(waitErr error) {
		b.mu.Lock()
		current := b.session == sessID && b.running
		if current {
			b.running = false
			b.zapretActive = false
		}
		b.mu.Unlock()
		if current {
			if waitErr != nil {
				b.onEvent("log", "WARN", fmt.Sprintf("[Zapret] Процесс winws.exe завершился: %v", waitErr))
			} else {
				b.onEvent("log", "INFO", "[Zapret] Процесс winws.exe остановлен")
			}
			b.onEvent("state_changed", "disconnected")
		}
	})
	if err != nil {
		b.mu.Lock()
		if b.session == sessID {
			b.running = false
			b.zapretActive = false
		}
		b.mu.Unlock()
		b.onEvent("state_changed", "disconnected")
		return err
	}

	b.onEvent("state_changed", "connected")
	return nil
}

func (b *Bridge) connectByeDPI(params ConnectParams, sessID uint64) error {
	settings := b.store.LoadSettings()
	if strings.TrimSpace(params.ByeDPIDir) != "" {
		settings.ByeDPIDir = strings.TrimSpace(params.ByeDPIDir)
	}
	if strings.TrimSpace(params.ByeDPIStrategy) != "" {
		settings.ByeDPIStrategy = strings.TrimSpace(params.ByeDPIStrategy)
	}
	if strings.TrimSpace(params.ByeDPISNI) != "" {
		settings.ByeDPISNI = strings.TrimSpace(params.ByeDPISNI)
	}
	if params.ByeDPISystemProxy != nil {
		settings.ByeDPISystemProxy = params.ByeDPISystemProxy
	}

	b.onEvent("state_changed", "connecting")

	ciadpiAddr, err := byedpi.Start(settings, DefaultByeDPIInternalPort, func(level, msg string) {
		b.onEvent("log", level, msg)
	}, func(waitErr error) {
		b.mu.Lock()
		current := b.session == sessID && b.running
		if current {
			b.running = false
			b.byedpiActive = false
		}
		b.mu.Unlock()
		if current {
			if b.store != nil {
				disableWindowsSystemProxy(b.store.Dir())
			}
			wg.DeactivateCustomDialer()
			if waitErr != nil {
				b.onEvent("log", "WARN", fmt.Sprintf("[ByeDPI] Процесс ciadpi.exe завершился: %v", waitErr))
			} else {
				b.onEvent("log", "INFO", "[ByeDPI] Процесс ciadpi.exe остановлен")
			}
			b.onEvent("state_changed", "disconnected")
		}
	})
	if err != nil {
		b.mu.Lock()
		if b.session == sessID {
			b.running = false
			b.byedpiActive = false
		}
		b.mu.Unlock()
		b.onEvent("state_changed", "disconnected")
		return err
	}

	port := normalizeProxyPort(params.ProxyPort)
	wg.SetProxyMode(params.ProxyMode, port)
	localProxyAddr, pErr := wg.ActivateCustomDialer(port, byedpiSocksDialer{socksAddr: ciadpiAddr})
	if pErr != nil {
		byedpi.Stop()
		b.mu.Lock()
		if b.session == sessID {
			b.running = false
			b.byedpiActive = false
		}
		b.mu.Unlock()
		b.onEvent("state_changed", "disconnected")
		return fmt.Errorf("запуск локального прокси 127.0.0.1:%d для ByeDPI: %w", port, pErr)
	}

	if params.ProxyMode {
		if b.store != nil {
			disableWindowsSystemProxy(b.store.Dir())
		}
		b.onEvent("log", "INFO", fmt.Sprintf("[ByeDPI] SOCKS5 %s активен для mihomo (трафик через ciadpi.exe %s)", localProxyAddr, ciadpiAddr))
	} else if resolveByeDPISystemProxySetting(settings) {
		cfgDir := ""
		if b.store != nil {
			cfgDir = b.store.Dir()
		}
		if err := enableWindowsSystemProxy(cfgDir, localProxyAddr); err != nil {
			b.onEvent("log", "WARN", fmt.Sprintf("[ByeDPI] Не удалось включить системный прокси Windows (%s): %v", localProxyAddr, err))
		} else {
			b.onEvent("log", "INFO", fmt.Sprintf("[ByeDPI] Системный прокси Windows переключён на %s (SOCKS5 + HTTP CONNECT → ciadpi.exe)", localProxyAddr))
		}
	} else {
		if b.store != nil {
			disableWindowsSystemProxy(b.store.Dir())
		}
		b.onEvent("log", "INFO", fmt.Sprintf("[ByeDPI] Локальный прокси %s (SOCKS5 + HTTP CONNECT) и %s (ciadpi.exe) запущены без системного прокси", localProxyAddr, ciadpiAddr))
	}

	b.onEvent("state_changed", "connected")
	return nil
}

// ReloadZapret restarts the running winws.exe process in-place with updated dir/strategy
// if Zapret is currently active. No-op when Zapret is not connected.
func (b *Bridge) ReloadZapret(dir, strategy string) error {
	b.mu.Lock()
	if !b.running || !b.zapretActive {
		b.mu.Unlock()
		return nil
	}
	params := b.lastParams
	params.Mode = "zapret"
	params.ZapretDir = strings.TrimSpace(dir)
	params.ZapretStrategy = strings.TrimSpace(strategy)
	b.lastParams = params
	b.session++
	sessID := b.session
	b.mu.Unlock()

	b.onEvent("log", "INFO", fmt.Sprintf("[Zapret] Горячий перезапуск со стратегией %s...", params.ZapretStrategy))
	return b.connectZapret(params, sessID)
}

// ReloadByeDPI restarts the running ciadpi.exe process in-place with updated strategy/SNI/settings
// if ByeDPI is currently active, flushing old proxied sockets so new connections use the new strategy immediately.
func (b *Bridge) ReloadByeDPI(s AppSettings) error {
	b.mu.Lock()
	if !b.running || !b.byedpiActive {
		b.mu.Unlock()
		return nil
	}
	params := b.lastParams
	params.Mode = "byedpi"
	params.ByeDPIDir = strings.TrimSpace(s.ByeDPIDir)
	params.ByeDPIStrategy = strings.TrimSpace(s.ByeDPIStrategy)
	params.ByeDPISNI = normalizeByeDPISNI(s.ByeDPISNI)
	params.ByeDPISystemProxy = s.ByeDPISystemProxy
	b.lastParams = params
	b.session++
	sessID := b.session
	b.mu.Unlock()

	b.onEvent("log", "INFO", fmt.Sprintf("[ByeDPI] Горячий перезапуск (стратегия: %s, SNI: %s)...", params.ByeDPIStrategy, params.ByeDPISNI))
	return b.connectByeDPI(params, sessID)
}

func (b *Bridge) Disconnect() {
	b.mu.Lock()
	c := b.core
	wasRunning := b.running
	b.session++
	b.running = false
	b.zapretActive = false
	b.byedpiActive = false
	b.core = nil
	if b.logFile != nil {
		b.logFile.Close()
		b.logFile = nil
	}
	b.mu.Unlock()

	if zapret.Stop() {
		log.Printf("[BRIDGE] Процесс Zapret (winws.exe) остановлен")
		b.onEvent("log", "INFO", "[Zapret] Остановлен")
	}
	if byedpi.Stop() {
		log.Printf("[BRIDGE] Процесс ByeDPI (ciadpi.exe) остановлен")
		b.onEvent("log", "INFO", "[ByeDPI] Остановлен")
	}
	if b.store != nil {
		if disableWindowsSystemProxy(b.store.Dir()) {
			b.onEvent("log", "INFO", "[ByeDPI] Системный прокси Windows восстановлен")
		}
	}
	wg.DeactivateCustomDialer()

	// Tear down WireGuard interface immediately — don't wait for core shutdown
	wg.Teardown()
	log.Printf("[BRIDGE] WG интерфейс снят по запросу пользователя")

	if c != nil {
		c.Stop()
	}
	if wasRunning {
		b.onEvent("state_changed", "disconnected")
	}
}

func (b *Bridge) IsRunning() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running
}

func (b *Bridge) IsZapretActive() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running && b.zapretActive
}

func (b *Bridge) IsByeDPIActive() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running && b.byedpiActive
}

func (b *Bridge) LastParams() ConnectParams {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastParams
}

func (b *Bridge) SendCaptchaResult(token string) {
	b.mu.Lock()
	c := b.core
	b.mu.Unlock()
	if c != nil {
		c.SolveCaptcha(token)
	}
}

func (b *Bridge) forwardEvents(events <-chan core.Event, sessID uint64) {
	for ev := range events {
		b.mu.Lock()
		stale := b.session != sessID
		b.mu.Unlock()
		if stale {
			continue
		}

		switch ev.Type {
		case core.EventState:
			b.onEvent("state_changed", ev.Status)

		case core.EventLog:
			b.mu.Lock()
			if b.logFile != nil {
				b.logFile.Write(ev.Level, ev.Message)
			}
			b.mu.Unlock()
			if ev.Level != "SKIP" {
				b.onEvent("log", ev.Level, ev.Message)
			}

		case core.EventStats:
			b.onEvent("stats", map[string]any{
				"active":     ev.Active,
				"bytes_up":   ev.BytesUp,
				"bytes_down": ev.BytesDown,
			})

		case core.EventError:
			b.onEvent("error", ev.Message)

		case core.EventEvent:
			switch ev.Name {
			case "wg_config":
				b.onEvent("log", "INFO", "[WG] Применение конфига...")
				wgLogf := func(msg string) {
					b.onEvent("log", "INFO", "[WG] "+msg)
					b.mu.Lock()
					if b.logFile != nil {
						b.logFile.Write("INFO", "[WG] "+msg)
					}
					b.mu.Unlock()
				}
				if err := wg.Apply(ev.Data, ev.TurnIPs, wgLogf); err != nil {
					b.onEvent("error", fmt.Sprintf("[WG] Ошибка: %v", err))
				} else {
					b.onEvent("log", "INFO", "[WG] Конфиг применён, туннель активен")
					b.onEvent("state_changed", "connected")
				}
			case "captcha_required":
				b.onEvent("captcha_required", ev.Data)
			case "ready":
				b.onEvent("log", "INFO", "[ЯДРО] Туннель готов к работе")
			default:
				b.onEvent("event", ev.Name)
			}
		}
	}

	b.mu.Lock()
	current := b.session == sessID
	curSession := b.session
	if current {
		b.running = false
		b.zapretActive = false
		b.byedpiActive = false
		b.core = nil
		if b.logFile != nil {
			b.logFile.Close()
			b.logFile = nil
		}
	}
	b.mu.Unlock()

	if !current {
		log.Printf("[BRIDGE] Завершение устаревшей сессии проигнорировано (актуальна #%d)", curSession)
		return
	}

	b.onEvent("state_changed", "disconnected")
	log.Printf("[BRIDGE] Ядро завершилось")
}
