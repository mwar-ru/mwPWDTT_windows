//go:build windows

package backend

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const (
	internetSettingsRegPath       = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	sysProxyStateFileName         = "byedpi_sysproxy_state.json"
	defaultSysProxyOverride       = "localhost;127.*;10.*;172.16.*;172.17.*;172.18.*;172.19.*;172.20.*;172.21.*;172.22.*;172.23.*;172.24.*;172.25.*;172.26.*;172.27.*;172.28.*;172.29.*;172.30.*;172.31.*;192.168.*;<local>"
	internetOptionRefresh         = 37
	internetOptionSettingsChanged = 39
)

type sysProxySavedState struct {
	Active          bool   `json:"active"`
	OurProxyServer  string `json:"ourProxyServer"`
	HadProxyEnable  bool   `json:"hadProxyEnable"`
	PrevProxyEnable uint32 `json:"prevProxyEnable"`
	HadProxyServer  bool   `json:"hadProxyServer"`
	PrevProxyServer string `json:"prevProxyServer"`
	HadOverride     bool   `json:"hadOverride"`
	PrevOverride    string `json:"prevOverride"`
}

var (
	sysProxyMu    sync.Mutex
	wininetDLL    = syscall.NewLazyDLL("wininet.dll")
	procSetOption = wininetDLL.NewProc("InternetSetOptionW")
)

func notifyWinInetProxyChanged() {
	if err := procSetOption.Find(); err != nil {
		return
	}
	_, _, _ = procSetOption.Call(0, internetOptionSettingsChanged, 0, 0)
	_, _, _ = procSetOption.Call(0, internetOptionRefresh, 0, 0)
}

func sysProxyStateFilePath(configDir string) string {
	if strings.TrimSpace(configDir) == "" {
		return ""
	}
	return filepath.Join(configDir, sysProxyStateFileName)
}

func enableWindowsSystemProxy(configDir, proxyAddr string) error {
	sysProxyMu.Lock()
	defer sysProxyMu.Unlock()

	proxyAddr = strings.TrimSpace(proxyAddr)
	if proxyAddr == "" {
		return nil
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsRegPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	statePath := sysProxyStateFilePath(configDir)
	var saved sysProxySavedState
	var haveExistingSaved bool
	if statePath != "" {
		if raw, rerr := os.ReadFile(statePath); rerr == nil {
			if json.Unmarshal(raw, &saved) == nil && saved.Active {
				haveExistingSaved = true
			}
		}
	}

	if !haveExistingSaved {
		saved = sysProxySavedState{
			Active:         true,
			OurProxyServer: proxyAddr,
		}
		if v, _, verr := k.GetIntegerValue("ProxyEnable"); verr == nil {
			saved.HadProxyEnable = true
			saved.PrevProxyEnable = uint32(v)
		}
		if v, _, verr := k.GetStringValue("ProxyServer"); verr == nil {
			saved.HadProxyServer = true
			saved.PrevProxyServer = v
		}
		if v, _, verr := k.GetStringValue("ProxyOverride"); verr == nil {
			saved.HadOverride = true
			saved.PrevOverride = v
		}
		if statePath != "" {
			if data, merr := json.MarshalIndent(saved, "", "  "); merr == nil {
				_ = os.WriteFile(statePath, data, 0o644)
			}
		}
	} else {
		saved.OurProxyServer = proxyAddr
		if statePath != "" {
			if data, merr := json.MarshalIndent(saved, "", "  "); merr == nil {
				_ = os.WriteFile(statePath, data, 0o644)
			}
		}
	}

	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return err
	}
	if err := k.SetStringValue("ProxyServer", proxyAddr); err != nil {
		return err
	}
	_ = k.SetStringValue("ProxyOverride", defaultSysProxyOverride)
	notifyWinInetProxyChanged()
	return nil
}

func disableWindowsSystemProxy(configDir string) bool {
	sysProxyMu.Lock()
	defer sysProxyMu.Unlock()

	statePath := sysProxyStateFilePath(configDir)
	if statePath == "" {
		return false
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		return false
	}
	var saved sysProxySavedState
	if err := json.Unmarshal(raw, &saved); err != nil || !saved.Active {
		_ = os.Remove(statePath)
		return false
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsRegPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()

	curServer, _, _ := k.GetStringValue("ProxyServer")
	// Only restore if the user/another tool hasn't overwritten ProxyServer with a different address.
	if saved.OurProxyServer == "" || strings.EqualFold(strings.TrimSpace(curServer), strings.TrimSpace(saved.OurProxyServer)) {
		if saved.HadProxyEnable {
			_ = k.SetDWordValue("ProxyEnable", saved.PrevProxyEnable)
		} else {
			_ = k.SetDWordValue("ProxyEnable", 0)
		}
		if saved.HadProxyServer {
			_ = k.SetStringValue("ProxyServer", saved.PrevProxyServer)
		} else {
			_ = k.DeleteValue("ProxyServer")
		}
		if saved.HadOverride {
			_ = k.SetStringValue("ProxyOverride", saved.PrevOverride)
		}
		notifyWinInetProxyChanged()
	}

	_ = os.Remove(statePath)
	return true
}
