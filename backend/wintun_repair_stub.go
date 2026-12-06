//go:build !windows

package backend

func repairWintunDriver(logf func(string)) error {
	return nil
}
