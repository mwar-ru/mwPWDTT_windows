package backend

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

var skippedZapretBats = map[string]bool{
	"service.bat":            true,
	"service_install.bat":    true,
	"service_remove.bat":     true,
	"service_status.bat":     true,
	"service_goodbye.bat":    true,
	"cloudflare_switch.bat":  true,
	"ipset_switch.bat":       true,
	"game_filter_switch.bat": true,
	"check_updates.bat":      true,
	"blockcheck.bat":         true,
	"install.bat":            true,
	"uninstall.bat":          true,
}

func isZapretStrategyBat(fileName string) bool {
	lower := strings.ToLower(strings.TrimSpace(fileName))
	if !strings.HasSuffix(lower, ".bat") {
		return false
	}
	if skippedZapretBats[lower] {
		return false
	}
	if strings.HasPrefix(lower, "service") || strings.HasPrefix(lower, "install") || strings.HasPrefix(lower, "uninstall") {
		return false
	}
	return true
}

func sortZapretStrategies(list []string) {
	sort.Slice(list, func(i, j int) bool {
		li := strings.ToLower(list[i])
		lj := strings.ToLower(list[j])
		gi := strings.HasPrefix(li, "general")
		gj := strings.HasPrefix(lj, "general")
		if gi != gj {
			return gi
		}
		if li == "general.bat" && lj != "general.bat" {
			return true
		}
		if lj == "general.bat" && li != "general.bat" {
			return false
		}
		return li < lj
	})
}

func candidateZapretDirs(customDir string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err == nil {
			p = abs
		}
		key := strings.ToLower(filepath.Clean(p))
		if !seen[key] {
			seen[key] = true
			out = append(out, filepath.Clean(p))
		}
	}

	if customDir != "" {
		add(customDir)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		add(exeDir)
		add(filepath.Join(exeDir, "zapret"))
		add(filepath.Join(exeDir, "zapret-discord-youtube"))
		parent := filepath.Dir(exeDir)
		add(parent)
		add(filepath.Join(parent, "zapret"))
		add(filepath.Join(parent, "zapret-discord-youtube"))
	}
	if cwd, err := os.Getwd(); err == nil {
		add(cwd)
		add(filepath.Join(cwd, "zapret"))
		add(filepath.Join(cwd, "zapret-discord-youtube"))
	}
	return out
}

func inspectZapretSingleDir(dir string) (winwsPath string, strategies []string, ok bool) {
	if dir == "" {
		return "", nil, false
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", nil, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if isZapretStrategyBat(e.Name()) {
			strategies = append(strategies, e.Name())
		}
	}
	sortZapretStrategies(strategies)

	for _, rel := range []string{filepath.Join("bin", "winws.exe"), "winws.exe"} {
		cand := filepath.Join(dir, rel)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			winwsPath = cand
			break
		}
	}
	return winwsPath, strategies, winwsPath != "" || len(strategies) > 0
}

// DiscoverZapret locates the zapret directory, winws.exe, and available strategy .bat files.
func DiscoverZapret(customDir, preferredStrategy string) ZapretInfo {
	customDir = strings.TrimSpace(customDir)
	info := ZapretInfo{
		CustomDir:  customDir,
		Strategies: []string{},
	}

	var dirs []string
	if customDir != "" {
		dirs = []string{customDir, filepath.Join(customDir, "zapret"), filepath.Join(customDir, "zapret-discord-youtube")}
	} else {
		dirs = candidateZapretDirs("")
	}

	for _, d := range dirs {
		winws, strats, ok := inspectZapretSingleDir(d)
		if ok {
			info.ResolvedDir = d
			info.WinwsPath = winws
			info.Strategies = strats
			info.Found = winws != "" && len(strats) > 0
			break
		}
	}

	if info.ResolvedDir == "" {
		if customDir != "" {
			info.ResolvedDir = customDir
		} else if exe, err := os.Executable(); err == nil {
			info.ResolvedDir = filepath.Dir(exe)
		}
	}

	info.Selected = pickZapretStrategy(info.Strategies, preferredStrategy)
	return info
}

func pickZapretStrategy(strategies []string, preferred string) string {
	preferred = strings.TrimSpace(preferred)
	if len(strategies) == 0 {
		if preferred != "" {
			return preferred
		}
		return "general (ALT).bat"
	}
	if preferred != "" {
		for _, s := range strategies {
			if strings.EqualFold(s, preferred) || strings.EqualFold(strings.TrimSuffix(s, ".bat"), strings.TrimSuffix(preferred, ".bat")) {
				return s
			}
		}
	}
	for _, def := range []string{"general (ALT).bat", "general.bat"} {
		for _, s := range strategies {
			if strings.EqualFold(s, def) {
				return s
			}
		}
	}
	return strategies[0]
}

// ParseZapretBat extracts the winws.exe executable path and CLI arguments from a flowseal
// zapret-discord-youtube strategy .bat file so winws.exe can be launched directly with
// CREATE_NO_WINDOW (completely hidden, no console window, and clean process termination).
func ParseZapretBat(dir, batFile string) (exePath string, args []string, err error) {
	batPath := batFile
	if !filepath.IsAbs(batPath) {
		batPath = filepath.Join(dir, batFile)
	}
	rawBytes, err := os.ReadFile(batPath)
	if err != nil {
		return "", nil, fmt.Errorf("чтение стратегии %s: %w", filepath.Base(batPath), err)
	}

	baseDir := filepath.Clean(dir) + string(filepath.Separator)
	binDir := filepath.Join(dir, "bin") + string(filepath.Separator)
	listsDir := filepath.Join(dir, "lists") + string(filepath.Separator)

	gameFilter := "12"
	if gfPath := filepath.Join(dir, "utils", "game_filter.enabled"); fileExists(gfPath) {
		gameFilter = "1024-65535"
	} else if gfPath2 := filepath.Join(dir, "bin", "game_filter.enabled"); fileExists(gfPath2) {
		gameFilter = "1024-65535"
	}

	text := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
	rawLines := strings.Split(text, "\n")

	// Join caret (^) line continuations
	var logicalLines []string
	var cur strings.Builder
	for _, line := range rawLines {
		trimmedRight := strings.TrimRight(line, " \t")
		if strings.HasSuffix(trimmedRight, "^") {
			cur.WriteString(strings.TrimSuffix(trimmedRight, "^"))
			cur.WriteString(" ")
			continue
		}
		if cur.Len() > 0 {
			cur.WriteString(trimmedRight)
			logicalLines = append(logicalLines, cur.String())
			cur.Reset()
		} else {
			logicalLines = append(logicalLines, trimmedRight)
		}
	}
	if cur.Len() > 0 {
		logicalLines = append(logicalLines, cur.String())
	}

	replacer := strings.NewReplacer(
		"%~dp0", baseDir,
		"%BIN%", binDir,
		"%bin%", binDir,
		"%LISTS%", listsDir,
		"%lists%", listsDir,
		"%GameFilter%", gameFilter,
		"%GAMEFILTER%", gameFilter,
		"%gamefilter%", gameFilter,
	)

	var winwsLine string
	for _, l := range logicalLines {
		tl := strings.TrimSpace(l)
		if tl == "" || strings.HasPrefix(tl, "::") || strings.HasPrefix(strings.ToLower(tl), "rem ") {
			continue
		}
		if strings.Contains(strings.ToLower(tl), "winws.exe") {
			winwsLine = replacer.Replace(tl)
			break
		}
	}

	if winwsLine == "" {
		return "", nil, fmt.Errorf("в файле %s не найден вызов winws.exe", filepath.Base(batPath))
	}

	tokens := splitBatchCommandLine(winwsLine)
	winwsIdx := -1
	for i, tok := range tokens {
		if strings.HasSuffix(strings.ToLower(tok), "winws.exe") {
			winwsIdx = i
			break
		}
	}
	if winwsIdx == -1 {
		return "", nil, fmt.Errorf("не удалось разобрать путь к winws.exe в %s", filepath.Base(batPath))
	}

	exeCandidate := tokens[winwsIdx]
	if !filepath.IsAbs(exeCandidate) {
		exeCandidate = filepath.Join(dir, exeCandidate)
	}
	if !fileExists(exeCandidate) {
		alt := filepath.Join(dir, "bin", "winws.exe")
		if fileExists(alt) {
			exeCandidate = alt
		} else {
			return "", nil, fmt.Errorf("не найден исполняемый файл %s", exeCandidate)
		}
	}

	return filepath.Clean(exeCandidate), tokens[winwsIdx+1:], nil
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func splitBatchCommandLine(line string) []string {
	var tokens []string
	var cur strings.Builder
	inQuotes := false

	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if (ch == ' ' || ch == '\t') && !inQuotes {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

type zapretRunner struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	done     chan struct{}
	strategy string
	dir      string
}

var zapret = &zapretRunner{}

func (z *zapretRunner) Start(customDir, strategy string, logf func(level, msg string), onExit func(err error)) error {
	z.Stop()

	info := DiscoverZapret(customDir, strategy)
	if info.ResolvedDir == "" {
		return fmt.Errorf("папка zapret не найдена — укажите путь к ней в «Настройках mwPWDTT»")
	}
	if len(info.Strategies) == 0 {
		return fmt.Errorf("в папке %s не найдены .bat файлы стратегий (general (ALT).bat и др.)", info.ResolvedDir)
	}

	chosen := pickZapretStrategy(info.Strategies, strategy)
	exePath, args, err := ParseZapretBat(info.ResolvedDir, chosen)
	if err != nil {
		return err
	}

	cmd := exec.Command(exePath, args...)
	cmd.Dir = info.ResolvedDir
	configureHiddenCmd(cmd)

	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("запуск winws.exe (%s): %w", chosen, err)
	}

	done := make(chan struct{})
	z.mu.Lock()
	z.cmd = cmd
	z.done = done
	z.strategy = chosen
	z.dir = info.ResolvedDir
	z.mu.Unlock()

	if logf != nil {
		logf("INFO", fmt.Sprintf("[Zapret] Стратегия «%s» запущена скрыто (PID %d)", strings.TrimSuffix(chosen, ".bat"), cmd.Process.Pid))
	}

	go func(c *exec.Cmd, ch chan struct{}, strat string) {
		waitErr := c.Wait()
		close(ch)

		z.mu.Lock()
		stillCurrent := z.cmd == c
		if stillCurrent {
			z.cmd = nil
			z.done = nil
		}
		z.mu.Unlock()

		if stillCurrent && onExit != nil {
			onExit(waitErr)
		}
	}(cmd, done, chosen)

	return nil
}

func (z *zapretRunner) Stop() bool {
	z.mu.Lock()
	cmd := z.cmd
	done := z.done
	z.cmd = nil
	z.done = nil
	z.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return false
	}
	_ = cmd.Process.Kill()
	if done != nil {
		<-done
	}
	return true
}

func (z *zapretRunner) IsRunning() bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.cmd != nil
}
