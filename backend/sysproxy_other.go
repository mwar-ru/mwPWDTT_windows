//go:build !windows

package backend

func enableWindowsSystemProxy(configDir, proxyAddr string) error {
	return nil
}

func disableWindowsSystemProxy(configDir string) bool {
	return false
}
