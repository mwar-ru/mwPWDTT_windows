//go:build windows

package main

import (
	"context"
	"embed"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/energye/systray"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pwdtt/backend"
	"pwdtt/internal/splittunnel"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/icons/icon.png
var appIcon []byte

//go:embed assets/icons/icon.ico
var trayIcon []byte

//go:embed assets/wintun.dll
var wintunDLL []byte

const mainWindowTitle = "mwPWDTT_windows"

var (
	trayReady    atomic.Bool
	trayStopping atomic.Bool
	trayStop     = make(chan struct{})
	trayExited   = make(chan struct{})
	trayStopOnce sync.Once
	trayExitOnce sync.Once

	domReady              atomic.Bool
	domReadyCh            = make(chan struct{})
	domReadyOnce          sync.Once
	restoreMaxOnFirstShow atomic.Bool
	restoreGuardUntil     atomic.Int64 // UnixNano: prevents hideMinimisedWindow from racing with a restore

	showWinPendingMu  sync.Mutex
	showWinPendingNav string
	showWinSig        = make(chan struct{}, 1)

	winStateMu     sync.Mutex
	trackedWinW    = 900
	trackedWinH    = 600
	trackedWinMax  = false
	savedWinW      = 900
	savedWinH      = 600
	savedWinMax    = false
	winStateDirty  = false
	winLastChanged time.Time
)

func initWindowTracker(w, h int, maximised, deferMaximise bool) {
	winStateMu.Lock()
	trackedWinW, trackedWinH, trackedWinMax = w, h, maximised
	savedWinW, savedWinH, savedWinMax = w, h, maximised
	winStateDirty = false
	winStateMu.Unlock()
	restoreMaxOnFirstShow.Store(deferMaximise)
}

func sampleAndMaybeSaveWindowState(app *backend.App, forceFlush bool) {
	if app == nil || !domReady.Load() {
		return
	}
	// Pure non-blocking Win32 query (zero Wails InvokeSync calls from background loop)
	_, visible, iconic, isMax, w, h := getMainWindowMetrics(mainWindowTitle)
	if visible && !iconic {
		winStateMu.Lock()
		if !isMax && w >= 800 && w <= 7680 && h >= 550 && h <= 4320 {
			if trackedWinW != w || trackedWinH != h {
				trackedWinW = w
				trackedWinH = h
				winStateDirty = true
				winLastChanged = time.Now()
			}
		}
		if trackedWinMax != isMax {
			trackedWinMax = isMax
			winStateDirty = true
			winLastChanged = time.Now()
		}
		winStateMu.Unlock()
	}

	winStateMu.Lock()
	shouldSave := winStateDirty && (forceFlush || time.Since(winLastChanged) >= 600*time.Millisecond)
	wToSave, hToSave, maxToSave := trackedWinW, trackedWinH, trackedWinMax
	if shouldSave {
		winStateDirty = false
		if wToSave == savedWinW && hToSave == savedWinH && maxToSave == savedWinMax {
			shouldSave = false
		} else {
			savedWinW, savedWinH, savedWinMax = wToSave, hToSave, maxToSave
		}
	}
	winStateMu.Unlock()

	if shouldSave {
		app.SaveWindowState(wToSave, hToSave, maxToSave)
	}
}

func markDomReady() {
	domReady.Store(true)
	domReadyOnce.Do(func() { close(domReadyCh) })
}

func waitDomReadyOrTimeout(maxWait time.Duration) {
	if domReady.Load() {
		return
	}
	select {
	case <-domReadyCh:
	case <-time.After(maxWait):
	}
}

func runWithTimeout(timeout time.Duration, fn func()) bool {
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func showMainWindowNow(ctx context.Context, navigateTo string) {
	// Extend restore guard so hideMinimisedWindow never races with unminimise/show
	restoreGuardUntil.Store(time.Now().Add(1800 * time.Millisecond).UnixNano())
	waitDomReadyOrTimeout(1200 * time.Millisecond)

	// Immediate non-blocking Win32 restore pass
	bringMainWindowToFront(mainWindowTitle)

	// Bounded Wails runtime restore (cannot wedge worker even if WebView2 UI thread is temporarily busy)
	runWithTimeout(1200*time.Millisecond, func() {
		wailsruntime.WindowUnminimise(ctx)
		wailsruntime.WindowShow(ctx)
		if restoreMaxOnFirstShow.CompareAndSwap(true, false) {
			wailsruntime.WindowMaximise(ctx)
		}
	})

	// Second Win32 bring-to-front + off-screen rescue after Wails updates its internal state
	bringMainWindowToFront(mainWindowTitle)

	// Self-healing verification: if Windows/DWM kept the window iconic or hidden during animation, nudge again
	go func() {
		time.Sleep(180 * time.Millisecond)
		if trayStopping.Load() {
			return
		}
		if !isMainWindowVisible(mainWindowTitle) || isMainWindowIconic(mainWindowTitle) {
			restoreGuardUntil.Store(time.Now().Add(1200 * time.Millisecond).UnixNano())
			bringMainWindowToFront(mainWindowTitle)
		}
	}()

	if navigateTo != "" {
		go func(path string) {
			waitDomReadyOrTimeout(1500 * time.Millisecond)
			wailsruntime.EventsEmit(ctx, "tray:navigate", path)
		}(navigateTo)
	}
}

// requestShowMainWindow arms the restore guard, nudges the Win32 HWND immediately via
// non-blocking ShowWindowAsync, and coalesces the request for the restore worker so
// systray's Win32 message thread can never block or drop clicks.
func requestShowMainWindow(navigateTo string) {
	restoreGuardUntil.Store(time.Now().Add(1800 * time.Millisecond).UnixNano())
	nudgeMainWindowVisible(mainWindowTitle)

	showWinPendingMu.Lock()
	if navigateTo != "" {
		showWinPendingNav = navigateTo
	}
	showWinPendingMu.Unlock()

	select {
	case showWinSig <- struct{}{}:
	default:
	}
}

func startShowWindowWorker(ctx context.Context) {
	go func() {
		for {
			select {
			case <-trayStop:
				return
			case <-showWinSig:
				showWinPendingMu.Lock()
				nav := showWinPendingNav
				showWinPendingNav = ""
				showWinPendingMu.Unlock()
				showMainWindowNow(ctx, nav)
			}
		}
	}()
}

func emitTrayEventAsync(ctx context.Context, eventName string) {
	go func() {
		waitDomReadyOrTimeout(1500 * time.Millisecond)
		wailsruntime.EventsEmit(ctx, eventName)
	}()
}

func startTray(ctx context.Context, app *backend.App) {
	startShowWindowWorker(ctx)

	go systray.Run(func() {
		if trayStopping.Load() {
			systray.Quit()
			return
		}

		enableNativeMenuTheme()
		trayIcons := backend.BuildTrayIcons(appIcon, trayIcon)
		currentIconVariant := backend.TrayIconIdle
		systray.SetIcon(trayIcons[currentIconVariant])
		systray.SetTooltip(mainWindowTitle)

		// Левый клик / двойной клик — асинхронно разворачиваем окно без блокировки потока трея
		systray.SetOnClick(func(systray.IMenu) { requestShowMainWindow("") })
		systray.SetOnDClick(func(systray.IMenu) { requestShowMainWindow("") })

		mShow := systray.AddMenuItem("Открыть mwPWDTT_windows", "Развернуть окно приложения")
		mShow.Click(func() { requestShowMainWindow("") })

		systray.AddSeparator()

		mToggleConn := systray.AddMenuItem("Подключить", "Подключить или отключить туннель")
		mToggleConn.Click(func() {
			emitTrayEventAsync(ctx, "tray:toggle_connect")
		})

		mProxyMode := systray.AddMenuItemCheckbox("Прокси mihomo (SOCKS5)", "Переключить режим SOCKS5-прокси для mihomo", false)
		mProxyMode.Click(func() {
			emitTrayEventAsync(ctx, "tray:toggle_proxy")
		})

		mSplitMode := systray.AddMenuItemCheckbox("Split Tunneling", "Включить или выключить раздельное туннелирование", false)
		mSplitMode.Click(func() {
			emitTrayEventAsync(ctx, "tray:toggle_split")
		})

		systray.AddSeparator()

		mForkSettings := systray.AddMenuItem("Настройки mwPWDTT", "Открыть настройки mwPWDTT_windows")
		mForkSettings.Click(func() {
			requestShowMainWindow("/mw-settings")
		})

		mOpenSplit := systray.AddMenuItem("Открыть Split Tunneling", "Перейти в раздел Split Tunneling")
		mOpenSplit.Click(func() {
			requestShowMainWindow("/split-tunnel")
		})

		systray.AddSeparator()

		mExit := systray.AddMenuItem("Выход", "Закрыть mwPWDTT_windows")
		mExit.Click(func() {
			go wailsruntime.Quit(ctx)
		})

		// Важно: помечаем трей готовым ДО регистрации SetTrayStateHandler,
		// чтобы начальное состояние из config.json применилось мгновенно при старте.
		trayReady.Store(true)

		backend.SetTrayStateHandler(func(st backend.TrayState) {
			if !trayReady.Load() || trayStopping.Load() {
				return
			}
			flushNativeMenuTheme()

			port := st.ProxyPort
			if port <= 0 {
				port = backend.DefaultProxyPort
			}

			switch st.TunnelState {
			case "connected":
				mToggleConn.SetTitle("Отключить")
				mToggleConn.Enable()
			case "connecting":
				mToggleConn.SetTitle("Отменить подключение...")
				mToggleConn.Enable()
			case "disconnecting":
				mToggleConn.SetTitle("Отключение...")
				mToggleConn.Disable()
			default:
				mToggleConn.SetTitle("Подключить")
				mToggleConn.Enable()
			}

			if st.ProxyMode {
				mProxyMode.Check()
				mProxyMode.SetTitle(fmt.Sprintf("Прокси mihomo (127.0.0.1:%d)", port))
			} else {
				mProxyMode.Uncheck()
				mProxyMode.SetTitle("Прокси mihomo (SOCKS5)")
			}

			if st.SplitSupported {
				mSplitMode.Show()
				if st.ProxyMode {
					mSplitMode.Uncheck()
					mSplitMode.Disable()
					mSplitMode.SetTitle("Split Tunneling (пауза — mihomo)")
				} else {
					mSplitMode.Enable()
					mSplitMode.SetTitle("Split Tunneling")
					if st.SplitEnabled {
						mSplitMode.Check()
					} else {
						mSplitMode.Uncheck()
					}
				}
			} else {
				mSplitMode.Hide()
			}

			tooltip := "mwPWDTT_windows — Отключён"
			if st.TunnelState == "connected" {
				if st.ProxyMode {
					if st.ProxyClientActive {
						tooltip = fmt.Sprintf("mwPWDTT_windows — Подключён (SOCKS5 :%d · клиент активен)", port)
					} else {
						tooltip = fmt.Sprintf("mwPWDTT_windows — Подключён (SOCKS5 :%d · ожидание клиента)", port)
					}
				} else if st.SplitEnabled {
					tooltip = "mwPWDTT_windows — Подключён (Split Tunnel)"
				} else {
					tooltip = "mwPWDTT_windows — Подключён"
				}
			} else if st.TunnelState == "connecting" {
				tooltip = "mwPWDTT_windows — Подключение..."
			} else if st.ProxyMode {
				tooltip = fmt.Sprintf("mwPWDTT_windows — SOCKS5 DIRECT (:%d)", port)
			}
			systray.SetTooltip(tooltip)
			nextVariant := backend.SelectTrayIconVariant(st)
			if nextVariant != currentIconVariant {
				if icoBytes, ok := trayIcons[nextVariant]; ok && len(icoBytes) > 0 {
					systray.SetIcon(icoBytes)
					currentIconVariant = nextVariant
				}
			}
		})

		go hideMinimisedWindow(ctx, app)
	}, func() {
		trayReady.Store(false)
		backend.SetTrayStateHandler(nil)
		trayExitOnce.Do(func() { close(trayExited) })
		if !trayStopping.Load() {
			requestShowMainWindow("")
		}
	})
}

func hideMinimisedWindow(ctx context.Context, app *backend.App) {
	waitDomReadyOrTimeout(2000 * time.Millisecond)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-trayStop:
			return
		case <-ticker.C:
			if !trayReady.Load() || !domReady.Load() || trayStopping.Load() {
				continue
			}
			// Never hide while a restore from tray / second instance is in progress.
			if time.Now().UnixNano() < restoreGuardUntil.Load() {
				continue
			}
			// Use pure non-blocking Win32 queries: hide ONLY once when transitioning
			// from visible+iconic -> hidden, so we never spam WindowHide while hidden in tray.
			_, visible, iconic, _, _, _ := getMainWindowMetrics(mainWindowTitle)
			if visible && iconic {
				runWithTimeout(800*time.Millisecond, func() {
					wailsruntime.WindowHide(ctx)
				})
				continue
			}
			if visible && !iconic {
				sampleAndMaybeSaveWindowState(app, false)
			}
		}
	}
}

func stopTray() {
	trayStopping.Store(true)
	trayStopOnce.Do(func() { close(trayStop) })
	if trayReady.Load() {
		systray.Quit()
		select {
		case <-trayExited:
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func main() {
	enableNativeMenuTheme()
	backend.InitWintun(wintunDLL)
	app := backend.NewApp()
	splitTunnel := splittunnel.NewService()
	secondInstanceLaunch := make(chan struct{}, 1)

	startHidden := app.ShouldStartHidden()
	initW, initH, initMax := app.GetSavedWindowState(900, 600, 800, 550)
	initWindowTracker(initW, initH, initMax, startHidden && initMax)
	startState := options.Normal
	if initMax && !startHidden {
		startState = options.Maximised
	}

	err := wails.Run(&options.App{
		Title:            mainWindowTitle,
		Width:            initW,
		Height:           initH,
		MinWidth:         800,
		MinHeight:        550,
		Frameless:        false,
		StartHidden:      startHidden,
		WindowStartState: startState,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 255, G: 255, B: 255, A: 1},
		OnStartup: func(ctx context.Context) {
			app.Startup(ctx)
			splitTunnel.Startup(ctx)
			startTray(ctx, app)
			go func() {
				for range secondInstanceLaunch {
					requestShowMainWindow("")
				}
			}()
		},
		OnDomReady: func(ctx context.Context) {
			markDomReady()
			if app.IsPostUpdateLaunch() {
				requestShowMainWindow("")
			}
		},
		OnBeforeClose: func(ctx context.Context) (prevent bool) {
			sampleAndMaybeSaveWindowState(app, true)
			return false
		},
		OnShutdown: func(ctx context.Context) {
			sampleAndMaybeSaveWindowState(app, true)
			stopTray()
			app.Shutdown(ctx)
			splitTunnel.Shutdown(ctx)
		},
		Bind: []interface{}{app, splitTunnel},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "pwdtt-windows-client",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				select {
				case secondInstanceLaunch <- struct{}{}:
				default:
				}
			},
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		panic(err)
	}
}
