//go:build windows

package main

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL                  = windows.NewLazySystemDLL("kernel32.dll")
	procGetProcAddr              = kernel32DLL.NewProc("GetProcAddress")
	procGetCurrentThreadId       = kernel32DLL.NewProc("GetCurrentThreadId")
	uxthemeDLL                   = windows.NewLazySystemDLL("uxtheme.dll")
	user32DLL                    = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW              = user32DLL.NewProc("FindWindowW")
	procShowWindow               = user32DLL.NewProc("ShowWindow")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procSetForegroundWindow      = user32DLL.NewProc("SetForegroundWindow")
	procBringWindowToTop         = user32DLL.NewProc("BringWindowToTop")
	procSetFocus                 = user32DLL.NewProc("SetFocus")
	procSetActiveWindow          = user32DLL.NewProc("SetActiveWindow")
	procGetForegroundWindow      = user32DLL.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32DLL.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput        = user32DLL.NewProc("AttachThreadInput")
	procSetWindowPos             = user32DLL.NewProc("SetWindowPos")
)

const (
	swRestore     = 9
	swShow        = 5
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpShowWindow = 0x0040
	hwndTopMost   = ^uintptr(0)     // (HWND)-1
	hwndNoTopMost = ^uintptr(0) - 1 // (HWND)-2
)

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

// bringMainWindowToFront forces the main application window to the foreground
// and gives it keyboard focus without leaving it permanently Always-On-Top.
func bringMainWindowToFront(windowTitle string) {
	titlePtr, err := syscall.UTF16PtrFromString(windowTitle)
	if err != nil {
		return
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
	if hwnd == 0 {
		return
	}

	fgHwnd, _, _ := procGetForegroundWindow.Call()
	var fgThread uintptr
	if fgHwnd != 0 {
		fgThread, _, _ = procGetWindowThreadProcessId.Call(fgHwnd, 0)
	}
	curThread, _, _ := procGetCurrentThreadId.Call()
	winThread, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)

	attachedFg := false
	if fgThread != 0 && curThread != 0 && fgThread != curThread {
		r, _, _ := procAttachThreadInput.Call(curThread, fgThread, 1)
		attachedFg = r != 0
	}
	attachedWin := false
	if winThread != 0 && fgThread != 0 && winThread != fgThread {
		r, _, _ := procAttachThreadInput.Call(winThread, fgThread, 1)
		attachedWin = r != 0
	}

	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swShow)
	}

	flags := uintptr(swpNoMove | swpNoSize | swpShowWindow)
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, flags)
	_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopMost, 0, 0, 0, 0, flags)
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	_, _, _ = procSetActiveWindow.Call(hwnd)
	_, _, _ = procSetFocus.Call(hwnd)

	if attachedWin {
		_, _, _ = procAttachThreadInput.Call(winThread, fgThread, 0)
	}
	if attachedFg {
		_, _, _ = procAttachThreadInput.Call(curThread, fgThread, 0)
	}
}
