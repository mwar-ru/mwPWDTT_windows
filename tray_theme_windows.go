//go:build windows

package main

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL                  = windows.NewLazySystemDLL("kernel32.dll")
	procGetProcAddr              = kernel32DLL.NewProc("GetProcAddress")
	procGetCurrentProcessId      = kernel32DLL.NewProc("GetCurrentProcessId")
	uxthemeDLL                   = windows.NewLazySystemDLL("uxtheme.dll")
	user32DLL                    = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows              = user32DLL.NewProc("EnumWindows")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW           = user32DLL.NewProc("GetWindowTextW")
	procIsWindow                 = user32DLL.NewProc("IsWindow")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procIsZoomed                 = user32DLL.NewProc("IsZoomed")
	procGetWindowRect            = user32DLL.NewProc("GetWindowRect")
	procMonitorFromWindow        = user32DLL.NewProc("MonitorFromWindow")
	procSystemParametersInfoW    = user32DLL.NewProc("SystemParametersInfoW")
	procShowWindowAsync          = user32DLL.NewProc("ShowWindowAsync")
	procAllowSetForegroundWindow = user32DLL.NewProc("AllowSetForegroundWindow")
	procSetForegroundWindow      = user32DLL.NewProc("SetForegroundWindow")
	procBringWindowToTop         = user32DLL.NewProc("BringWindowToTop")
	procSetWindowPos             = user32DLL.NewProc("SetWindowPos")
	procSwitchToThisWindow       = user32DLL.NewProc("SwitchToThisWindow")
	procKeybdEvent               = user32DLL.NewProc("keybd_event")
)

const (
	swShowNormal         = 1
	swShowMaximized      = 3
	swShow               = 5
	swRestore            = 9
	swpNoSize            = 0x0001
	swpNoMove            = 0x0002
	swpNoZOrder          = 0x0004
	swpShowWindow        = 0x0040
	swpAsyncWinPos       = 0x4000
	hwndTopMost          = ^uintptr(0)     // (HWND)-1
	hwndNoTopMost        = ^uintptr(0) - 1 // (HWND)-2
	monitorDefaultToNull = 0
	spiGetWorkArea       = 0x0030
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type enumWindowSearch struct {
	curPID uintptr
	title  string
	found  uintptr
	buf    [256]uint16
}

var (
	mainHwndMu          sync.Mutex
	cachedMainHwnd      uintptr
	enumOwnWindowCbOnce sync.Once
	enumOwnWindowCb     uintptr
)

func getEnumOwnWindowCb() uintptr {
	enumOwnWindowCbOnce.Do(func() {
		enumOwnWindowCb = syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
			st := (*enumWindowSearch)(unsafe.Pointer(lparam))
			var pid uint32
			_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			if uintptr(pid) != st.curPID {
				return 1
			}
			n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&st.buf[0])), uintptr(len(st.buf)))
			if n == 0 {
				return 1
			}
			if syscall.UTF16ToString(st.buf[:n]) == st.title {
				st.found = hwnd
				return 0 // stop enumeration
			}
			return 1
		})
	})
	return enumOwnWindowCb
}

// findOwnMainWindow locates the main top-level window belonging strictly to the current
// process (matched by PID + exact title), avoiding false matches against Windows Explorer
// or terminal windows that happen to have the same folder name in their title.
func findOwnMainWindow(windowTitle string) uintptr {
	mainHwndMu.Lock()
	if cachedMainHwnd != 0 {
		ok, _, _ := procIsWindow.Call(cachedMainHwnd)
		if ok != 0 {
			hwnd := cachedMainHwnd
			mainHwndMu.Unlock()
			return hwnd
		}
		cachedMainHwnd = 0
	}
	mainHwndMu.Unlock()

	curPID, _, _ := procGetCurrentProcessId.Call()
	search := &enumWindowSearch{
		curPID: curPID,
		title:  windowTitle,
	}
	_, _, _ = procEnumWindows.Call(getEnumOwnWindowCb(), uintptr(unsafe.Pointer(search)))

	if search.found != 0 {
		mainHwndMu.Lock()
		cachedMainHwnd = search.found
		mainHwndMu.Unlock()
	}
	return search.found
}

// getMainWindowMetrics reads visibility, minimised/maximised state and outer dimensions
// using pure kernel-side Win32 queries (never sends cross-thread SendMessage, cannot deadlock).
func getMainWindowMetrics(windowTitle string) (hwnd uintptr, visible, iconic, maximised bool, width, height int) {
	hwnd = findOwnMainWindow(windowTitle)
	if hwnd == 0 {
		return 0, false, false, false, 0, 0
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	ico, _, _ := procIsIconic.Call(hwnd)
	zoom, _, _ := procIsZoomed.Call(hwnd)
	visible = vis != 0
	iconic = ico != 0
	maximised = zoom != 0
	if visible && !iconic && !maximised {
		var rc winRect
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok != 0 {
			width = int(rc.Right - rc.Left)
			height = int(rc.Bottom - rc.Top)
		}
	}
	return hwnd, visible, iconic, maximised, width, height
}

func isMainWindowVisible(windowTitle string) bool {
	hwnd := findOwnMainWindow(windowTitle)
	if hwnd == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	return vis != 0
}

func isMainWindowIconic(windowTitle string) bool {
	hwnd := findOwnMainWindow(windowTitle)
	if hwnd == 0 {
		return false
	}
	ico, _, _ := procIsIconic.Call(hwnd)
	return ico != 0
}

// nudgeMainWindowVisible issues a pure non-blocking ShowWindowAsync immediately from
// the tray click handler so Windows begins restoring the HWND in <1ms without waiting
// on any Go worker or Wails InvokeSync queue.
func nudgeMainWindowVisible(windowTitle string) {
	hwnd := findOwnMainWindow(windowTitle)
	if hwnd == 0 {
		return
	}
	ico, _, _ := procIsIconic.Call(hwnd)
	if ico != 0 {
		_, _, _ = procShowWindowAsync.Call(hwnd, swRestore)
		return
	}
	zoom, _, _ := procIsZoomed.Call(hwnd)
	if zoom != 0 {
		_, _, _ = procShowWindowAsync.Call(hwnd, swShowMaximized)
		return
	}
	_, _, _ = procShowWindowAsync.Call(hwnd, swShow)
}

// enableNativeMenuTheme enables automatic Windows 10/11 Dark & Light theme
// rendering for Win32 popup menus (including the system tray context menu).
func enableNativeMenuTheme() {
	if err := uxthemeDLL.Load(); err != nil {
		return
	}
	h := uxthemeDLL.Handle()
	// Ordinal 135: SetPreferredAppMode(AllowDark = 1)
	if addr, _, _ := procGetProcAddr.Call(h, uintptr(135)); addr != 0 {
		_, _, _ = syscall.SyscallN(addr, 1)
	}
	// Ordinal 136: FlushMenuThemes()
	if addr, _, _ := procGetProcAddr.Call(h, uintptr(136)); addr != 0 {
		_, _, _ = syscall.SyscallN(addr)
	}
}

func flushNativeMenuTheme() {
	if err := uxthemeDLL.Load(); err != nil {
		return
	}
	if addr, _, _ := procGetProcAddr.Call(uxthemeDLL.Handle(), uintptr(136)); addr != 0 {
		_, _, _ = syscall.SyscallN(addr)
	}
}

// ensureWindowOnScreen rescues a window that ended up off-screen (e.g. at -32000,-32000
// or on a disconnected monitor) by moving it cleanly into the primary monitor work area.
func ensureWindowOnScreen(hwnd uintptr) {
	ico, _, _ := procIsIconic.Call(hwnd)
	if ico != 0 {
		return
	}
	var rc winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok == 0 {
		return
	}
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNull)
	offscreen := mon == 0 || rc.Left < -10000 || rc.Top < -10000 || w < 300 || h < 200
	if !offscreen {
		return
	}

	var wa winRect
	if ok, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0); ok == 0 {
		wa = winRect{Left: 0, Top: 0, Right: 1280, Bottom: 800}
	}
	waW := int(wa.Right - wa.Left)
	waH := int(wa.Bottom - wa.Top)
	if w < 800 || w > waW {
		w = 960
		if w > waW-40 {
			w = waW - 40
		}
	}
	if h < 550 || h > waH {
		h = 640
		if h > waH-40 {
			h = waH - 40
		}
	}
	x := int(wa.Left) + (waW-w)/2
	y := int(wa.Top) + (waH-h)/2
	if x < int(wa.Left) {
		x = int(wa.Left)
	}
	if y < int(wa.Top) {
		y = int(wa.Top)
	}
	_, _, _ = procSetWindowPos.Call(
		hwnd,
		0,
		uintptr(x),
		uintptr(y),
		uintptr(w),
		uintptr(h),
		uintptr(swpNoZOrder|swpShowWindow|swpAsyncWinPos),
	)
}

// bringMainWindowToFront forces our process's main application window to the foreground
// using strictly non-blocking Win32 calls (ShowWindowAsync + SWP_ASYNCWINDOWPOS) so it
// can never deadlock the UI or systray threads.
func bringMainWindowToFront(windowTitle string) {
	hwnd := findOwnMainWindow(windowTitle)
	if hwnd == 0 {
		return
	}

	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		_, _, _ = procShowWindowAsync.Call(hwnd, swRestore)
	} else {
		zoom, _, _ := procIsZoomed.Call(hwnd)
		if zoom != 0 {
			_, _, _ = procShowWindowAsync.Call(hwnd, swShowMaximized)
		} else {
			_, _, _ = procShowWindowAsync.Call(hwnd, swShow)
		}
	}

	ensureWindowOnScreen(hwnd)

	curPID, _, _ := procGetCurrentProcessId.Call()
	_, _, _ = procAllowSetForegroundWindow.Call(curPID)
	// Synthesize a zero virtual-key event so Windows allows SetForegroundWindow
	// from a background thread without requiring AttachThreadInput.
	_, _, _ = procKeybdEvent.Call(0, 0, 0, 0)

	flags := uintptr(swpNoMove | swpNoSize | swpShowWindow | swpAsyncWinPos)
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, flags)
	_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopMost, 0, 0, 0, 0, flags)
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	_, _, _ = procSwitchToThisWindow.Call(hwnd, 1)
}
