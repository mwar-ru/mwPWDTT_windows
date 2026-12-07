package backend

import "sync"

var (
	trayStateMu        sync.Mutex
	trayStateHandler   func(TrayState)
	lastTrayState      *TrayState
	proxyClientActive  bool
	trayDispatchOnce   sync.Once
	trayUpdateSignalCh = make(chan struct{}, 1)
)

func startTrayDispatcher() {
	go func() {
		for range trayUpdateSignalCh {
			trayStateMu.Lock()
			fn := trayStateHandler
			var pending *TrayState
			if lastTrayState != nil {
				cp := *lastTrayState
				cp.ProxyClientActive = proxyClientActive
				pending = &cp
			}
			trayStateMu.Unlock()

			if fn != nil && pending != nil {
				fn(*pending)
			}
		}
	}()
}

// scheduleTrayDispatch coalesces tray icon/menu updates into a single non-blocking
// worker goroutine so Wails RPCs and SOCKS5 traffic never block when a Win32 tray
// context menu is open.
func scheduleTrayDispatch() {
	trayDispatchOnce.Do(startTrayDispatcher)
	select {
	case trayUpdateSignalCh <- struct{}{}:
	default:
	}
}

// InitTrayStateFromSettings seeds the initial tray state from persisted config.json
// before WebView2 finishes loading, so the tray icon and menu show the right status ring immediately.
func InitTrayStateFromSettings(s AppSettings) {
	trayStateMu.Lock()
	if lastTrayState != nil {
		trayStateMu.Unlock()
		return
	}
	port := s.ProxyPort
	if port <= 0 {
		port = DefaultProxyPort
	}
	initSt := TrayState{
		TunnelState:       "idle",
		ProxyMode:         s.ProxyMode,
		ProxyPort:         port,
		ProxyClientActive: proxyClientActive,
	}
	lastTrayState = &initSt
	hasHandler := trayStateHandler != nil
	trayStateMu.Unlock()

	if hasHandler {
		scheduleTrayDispatch()
	}
}

// SetTrayStateHandler registers a callback (used by main_windows.go) that updates
// the native system tray menu whenever connection or routing mode state changes.
func SetTrayStateHandler(fn func(TrayState)) {
	trayStateMu.Lock()
	trayStateHandler = fn
	hasState := lastTrayState != nil
	trayStateMu.Unlock()

	if fn != nil && hasState {
		scheduleTrayDispatch()
	}
}

// UpdateTrayState is called from the Wails frontend whenever tunnel or mode state changes.
func (a *App) UpdateTrayState(st TrayState) {
	trayStateMu.Lock()
	st.ProxyClientActive = proxyClientActive
	cp := st
	lastTrayState = &cp
	hasHandler := trayStateHandler != nil
	trayStateMu.Unlock()

	if hasHandler {
		scheduleTrayDispatch()
	}
}

// SetProxyClientActive updates whether an external SOCKS5 client (e.g. mihomo) is
// currently using the local SOCKS5 proxy, immediately refreshing the tray icon.
func SetProxyClientActive(active bool) {
	trayStateMu.Lock()
	if proxyClientActive == active {
		trayStateMu.Unlock()
		return
	}
	proxyClientActive = active
	hasWork := trayStateHandler != nil && lastTrayState != nil
	if lastTrayState != nil {
		lastTrayState.ProxyClientActive = active
	}
	trayStateMu.Unlock()

	if hasWork {
		scheduleTrayDispatch()
	}
}

// GetStartMinimized returns whether the app should start hidden in the system tray.
func (a *App) GetStartMinimized() bool {
	return a.store.LoadSettings().StartMinimized
}

// SetStartMinimized persists the start-minimized-to-tray preference in config.json.
func (a *App) SetStartMinimized(v bool) error {
	return a.store.UpdateSettings(func(settings *AppSettings) {
		settings.StartMinimized = v
	})
}

// ShouldStartHidden is read by main_windows.go before wails.Run creates the window.
// If the app was just updated, it always starts visible (not hidden in tray) so the user sees the update notes.
func (a *App) ShouldStartHidden() bool {
	if a.IsPostUpdateLaunch() {
		return false
	}
	return a.store.LoadSettings().StartMinimized
}

// GetSavedWindowState returns the last persisted window width, height, and maximised state,
// falling back to defaultW/defaultH and clamping to [minW..7680] x [minH..4320].
func (a *App) GetSavedWindowState(defaultW, defaultH, minW, minH int) (width, height int, maximised bool) {
	s := a.store.LoadSettings()
	w := s.WindowWidth
	h := s.WindowHeight
	if w < minW || w > 7680 {
		w = defaultW
	}
	if h < minH || h > 4320 {
		h = defaultH
	}
	return w, h, s.WindowMaximised
}

// SaveWindowState persists the current window dimensions and maximised flag into config.json atomically.
func (a *App) SaveWindowState(width, height int, maximised bool) {
	if a == nil || a.store == nil {
		return
	}
	_ = a.store.UpdateSettings(func(s *AppSettings) {
		if width >= 800 && width <= 7680 && height >= 550 && height <= 4320 {
			s.WindowWidth = width
			s.WindowHeight = height
		}
		s.WindowMaximised = maximised
	})
}
