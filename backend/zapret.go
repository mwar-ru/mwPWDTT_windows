package backend

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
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

func normalizeStrategyForSort(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.TrimSuffix(s, ".bat")
	var b strings.Builder
	lastSpace := true
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '(' || ch == ')' || ch == '_' || ch == '-' || ch == ' ' || ch == '\t' {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteByte(ch)
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

func isASCIIDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

func compareNaturalStrings(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		da := isASCIIDigit(a[ia])
		db := isASCIIDigit(b[ib])
		if da && db {
			ja := ia
			for ja < len(a) && isASCIIDigit(a[ja]) {
				ja++
			}
			jb := ib
			for jb < len(b) && isASCIIDigit(b[jb]) {
				jb++
			}
			na, _ := strconv.Atoi(a[ia:ja])
			nb, _ := strconv.Atoi(b[ib:jb])
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			ia = ja
			ib = jb
			continue
		}
		if a[ia] != b[ib] {
			if a[ia] < b[ib] {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return 0
}

func compareZapretStrategyNames(a, b string) int {
	na := normalizeStrategyForSort(a)
	nb := normalizeStrategyForSort(b)
	if cmp := compareNaturalStrings(na, nb); cmp != 0 {
		return cmp
	}
	la := strings.ToLower(strings.TrimSpace(a))
	lb := strings.ToLower(strings.TrimSpace(b))
	if la < lb {
		return -1
	}
	if la > lb {
		return 1
	}
	return 0
}

func sortZapretStrategies(list []string) {
	sort.Slice(list, func(i, j int) bool {
		return compareZapretStrategyNames(list[i], list[j]) < 0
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

	for _, rel := range []string{
		filepath.Join("bin", "winws2.exe"),
		"winws2.exe",
		filepath.Join("bin", "winws.exe"),
		"winws.exe",
	} {
		cand := filepath.Join(dir, rel)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			winwsPath = cand
			break
		}
	}
	return winwsPath, strategies, winwsPath != "" || len(strategies) > 0
}

// DiscoverZapret locates the zapret directory, winws2.exe/winws.exe, installed version, and available strategy .bat files.
func DiscoverZapret(customDir, preferredStrategy string) ZapretInfo {
	customDir = strings.TrimSpace(customDir)
	info := ZapretInfo{
		CustomDir:          customDir,
		Strategies:         []string{},
		RecommendedVersion: RecommendedZapretVersion,
		ReleasesURL:        ZapretReleasesPageURL,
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

	if info.ResolvedDir != "" {
		info.InstalledVersion = readInstalledZapretVersion(info.ResolvedDir)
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

// resolveZapretGameFilters replicates :game_switch_status from flowseal/zapret-discord-youtube service.bat (v1.10.4+ and v2.0.0+).
func resolveZapretGameFilters(dir string) (gameFilter, gameFilterTCP, gameFilterUDP string) {
	gameFilter = "12"
	gameFilterTCP = "12"
	gameFilterUDP = "12"

	var flagPath string
	for _, rel := range []string{
		filepath.Join("utils", "game_filter.enabled"),
		filepath.Join("bin", "game_filter.enabled"),
	} {
		cand := filepath.Join(dir, rel)
		if fileExists(cand) {
			flagPath = cand
			break
		}
	}
	if flagPath == "" {
		return
	}

	raw, err := os.ReadFile(flagPath)
	if err != nil {
		return
	}

	mode := ""
	tcpRange := "1024-65535"
	udpRange := "1024-65535"
	hasKV := false

	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, hasEq := strings.Cut(line, "=")
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if hasEq {
			hasKV = true
			switch k {
			case "mode":
				mode = strings.ToLower(v)
			case "tcp":
				if v != "" {
					tcpRange = v
				} else {
					mode = "tcp"
				}
			case "udp":
				if v != "" {
					udpRange = v
				} else {
					mode = "udp"
				}
			case "all":
				mode = "all"
			}
		} else {
			switch k {
			case "all", "enabled", "1", "true":
				mode = "all"
			case "tcp":
				mode = "tcp"
			case "udp":
				mode = "udp"
			case "disabled":
				mode = "disabled"
			}
		}
	}

	if !hasKV && mode == "" {
		mode = "all"
	}

	switch mode {
	case "all":
		gameFilter = tcpRange
		gameFilterTCP = tcpRange
		gameFilterUDP = udpRange
	case "tcp":
		gameFilter = tcpRange
		gameFilterTCP = tcpRange
		gameFilterUDP = "12"
	case "udp":
		gameFilter = udpRange
		gameFilterTCP = "12"
		gameFilterUDP = udpRange
	default:
		gameFilter = "12"
		gameFilterTCP = "12"
		gameFilterUDP = "12"
	}
	return
}

// resolveZapretYoutubeWS replicates :youtube_ws_status from flowseal/zapret-discord-youtube v2.0.0 service.bat.
func resolveZapretYoutubeWS(dir string) (youtubeWSOptions, youtubeWSProfile string) {
	wsFile := filepath.Join(dir, "utils", "youtube_ws.enabled")
	requestedMode := "ws-disorder"
	if raw, err := os.ReadFile(wsFile); err == nil {
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), "mode") {
				val := strings.ToLower(strings.TrimSpace(v))
				if val != "" {
					requestedMode = val
				}
			}
		}
	} else {
		if st, err := os.Stat(filepath.Join(dir, "utils")); err == nil && st.IsDir() {
			_ = os.WriteFile(wsFile, []byte("mode=ws-disorder\r\n"), 0o644)
		}
	}

	var actions, extra string
	switch requestedMode {
	case "disabled":
		return "", ""
	case "ws-fake":
		actions = "--lua-desync=fake:blob=gz:tcp_seq=-10000:tcp_ack=-66000:ip_id=zero:repeats=5 --lua-desync=multidisorder:pos=1,midsld:ip_id=zero"
		extra = "--blob=gz:0x00000000"
	case "ws-disorder2":
		actions = "--lua-desync=multidisorder:pos=1,sld+2,midsld+2,endhost-3:ip_id=zero"
	default: // "ws-disorder"
		actions = "--lua-desync=multidisorder:pos=1,midsld-1:ip_id=zero"
	}

	youtubeWSOptions = `--wf-tcp-empty=1 --ipcache-hostname=1 --lua-init=@"..\lua\wssize-compensate.lua" --lua-init=@"..\lua\wssize-retry.lua"`
	if extra != "" {
		youtubeWSOptions += " " + extra
	}
	youtubeWSProfile = `--name=GooglevideoWS --filter-tcp=443 --hostlist-domains=googlevideo.com --payload=all --in-range=-s1 --lua-desync=wssize_first_retry --lua-desync=wssize_compensate --in-range=x --lua-desync=wssize:wsize=1:scale=1 --payload=tls_client_hello ` + actions + ` --new`
	return youtubeWSOptions, youtubeWSProfile
}

// ensureZapretUserLists replicates :load_user_lists from flowseal/zapret-discord-youtube service.bat.
func ensureZapretUserLists(dir string) {
	listsDir := filepath.Join(dir, "lists")
	if st, err := os.Stat(listsDir); err != nil || !st.IsDir() {
		return
	}

	defaults := []struct {
		name    string
		content string
	}{
		{"ipset-exclude-user.txt", "203.0.113.113/32\r\n"},
		{"list-general-user.txt", "# Never leave this file empty\r\ndomain.example.abc\r\n"},
		{"list-exclude-user.txt", "domain.example.abc\r\n"},
	}

	for _, d := range defaults {
		p := filepath.Join(listsDir, d.name)
		if !fileExists(p) {
			_ = os.WriteFile(p, []byte(d.content), 0o644)
		}
	}
}

func isWinwsExeToken(tok string) bool {
	lower := strings.ToLower(strings.TrimSpace(tok))
	return strings.HasSuffix(lower, "winws2.exe") || strings.HasSuffix(lower, "winws.exe")
}

// ParseZapretBat extracts the winws2.exe / winws.exe executable path and CLI arguments from a flowseal strategy .bat file.
func ParseZapretBat(dir, batFile string) (exePath string, args []string, err error) {
	batPath := batFile
	if !filepath.IsAbs(batPath) {
		batPath = filepath.Join(dir, batFile)
	}
	rawBytes, err := os.ReadFile(batPath)
	if err != nil {
		return "", nil, fmt.Errorf("чтение стратегии %s: %w", filepath.Base(batPath), err)
	}

	ensureZapretUserLists(dir)

	baseDir := filepath.Clean(dir) + string(filepath.Separator)
	binDir := filepath.Join(dir, "bin") + string(filepath.Separator)
	listsDir := filepath.Join(dir, "lists") + string(filepath.Separator)
	luaDir := filepath.Join(dir, "lua") + string(filepath.Separator)
	gameFilter, gameFilterTCP, gameFilterUDP := resolveZapretGameFilters(dir)
	youtubeWSOptions, youtubeWSProfile := resolveZapretYoutubeWS(dir)

	text := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
	rawLines := strings.Split(text, "\n")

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
			ts := strings.TrimSpace(trimmedRight)
			if ts == "" || strings.HasPrefix(ts, "::") || strings.HasPrefix(strings.ToLower(ts), "rem ") {
				continue
			}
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
		"%LUA%", luaDir,
		"%lua%", luaDir,
		"%GameFilterTCP%", gameFilterTCP,
		"%GAMEFILTERTCP%", gameFilterTCP,
		"%gamefiltertcp%", gameFilterTCP,
		"%GameFilterUDP%", gameFilterUDP,
		"%GAMEFILTERUDP%", gameFilterUDP,
		"%gamefilterudp%", gameFilterUDP,
		"%GameFilter%", gameFilter,
		"%GAMEFILTER%", gameFilter,
		"%gamefilter%", gameFilter,
		"%YoutubeWSOptions%", youtubeWSOptions,
		"%YOUTUBEWSOPTIONS%", youtubeWSOptions,
		"%youtubewsoptions%", youtubeWSOptions,
		"%YoutubeWSProfile%", youtubeWSProfile,
		"%YOUTUBEWSPROFILE%", youtubeWSProfile,
		"%youtubewsprofile%", youtubeWSProfile,
	)

	var winwsLine string
	for _, l := range logicalLines {
		tl := strings.TrimSpace(l)
		if tl == "" || strings.HasPrefix(tl, "::") || strings.HasPrefix(strings.ToLower(tl), "rem ") {
			continue
		}
		lower := strings.ToLower(tl)
		if strings.Contains(lower, "winws2.exe") || strings.Contains(lower, "winws.exe") {
			winwsLine = replacer.Replace(tl)
			break
		}
	}

	if winwsLine == "" {
		return "", nil, fmt.Errorf("в файле %s не найден вызов winws2.exe / winws.exe", filepath.Base(batPath))
	}

	tokens := splitBatchCommandLine(winwsLine)
	winwsIdx := -1
	for i, tok := range tokens {
		if isWinwsExeToken(tok) {
			winwsIdx = i
			break
		}
	}
	if winwsIdx == -1 {
		return "", nil, fmt.Errorf("не удалось разобрать путь к winws2.exe / winws.exe в %s", filepath.Base(batPath))
	}

	exeCandidate := tokens[winwsIdx]
	if !filepath.IsAbs(exeCandidate) {
		exeCandidate = filepath.Join(dir, exeCandidate)
	}
	if !fileExists(exeCandidate) {
		foundAlt := ""
		for _, altName := range []string{"winws2.exe", "winws.exe"} {
			alt := filepath.Join(dir, "bin", altName)
			if fileExists(alt) {
				foundAlt = alt
				break
			}
		}
		if foundAlt != "" {
			exeCandidate = foundAlt
		} else {
			return "", nil, fmt.Errorf("не найден исполняемый файл %s", exeCandidate)
		}
	}

	return filepath.Clean(exeCandidate), tokens[winwsIdx+1:], nil
}

func buildWinDivertPortClause(field, spec string) string {
	var parts []string
	for _, raw := range strings.Split(spec, ",") {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		neg := false
		if strings.HasPrefix(item, "~") {
			neg = true
			item = strings.TrimSpace(item[1:])
		}
		if loStr, hiStr, ok := strings.Cut(item, "-"); ok {
			lo, err1 := strconv.Atoi(strings.TrimSpace(loStr))
			hi, err2 := strconv.Atoi(strings.TrimSpace(hiStr))
			if err1 == nil && err2 == nil && lo > 0 && hi >= lo {
				if neg {
					parts = append(parts, fmt.Sprintf("(%s < %d or %s > %d)", field, lo, field, hi))
				} else {
					parts = append(parts, fmt.Sprintf("(%s >= %d and %s <= %d)", field, lo, field, hi))
				}
			}
			continue
		}
		p, err := strconv.Atoi(item)
		if err == nil && p > 0 {
			if neg {
				parts = append(parts, fmt.Sprintf("(%s != %d)", field, p))
			} else {
				parts = append(parts, fmt.Sprintf("(%s == %d)", field, p))
			}
		}
	}
	return strings.Join(parts, " or ")
}

// BuildZapretProxyRawFilter creates a WinDivert filter for winws2.exe / winws.exe (--wf-raw) that
// restricts DPI desync exclusively to traffic leaving/entering the physical NIC on our
// SOCKS5 proxy's dedicated source port pool (45000..45999) and excludes mihomo's Fake-IP (198.18.0.0/15).
func BuildZapretProxyRawFilter(tcpSpec, udpSpec string, physIfIndex uint32, portMin, portMax int) string {
	tcpOutPorts := buildWinDivertPortClause("tcp.DstPort", tcpSpec)
	tcpInPorts := buildWinDivertPortClause("tcp.SrcPort", tcpSpec)
	udpOutPorts := buildWinDivertPortClause("udp.DstPort", udpSpec)

	var outBranches []string
	if tcpOutPorts != "" {
		outBranches = append(outBranches,
			fmt.Sprintf("(tcp and tcp.SrcPort >= %d and tcp.SrcPort <= %d and (tcp.Syn or tcp.Rst or tcp.Fin or tcp.PayloadLength>0) and (%s))",
				portMin, portMax, tcpOutPorts))
	}
	if udpOutPorts != "" {
		outBranches = append(outBranches,
			fmt.Sprintf("(udp and udp.SrcPort >= %d and udp.SrcPort <= %d and (%s))",
				portMin, portMax, udpOutPorts))
	}

	var dirBranches []string
	if len(outBranches) > 0 {
		dirBranches = append(dirBranches, fmt.Sprintf("(outbound and (%s))", strings.Join(outBranches, " or ")))
	}
	if tcpInPorts != "" {
		dirBranches = append(dirBranches,
			fmt.Sprintf("(inbound and tcp and tcp.DstPort >= %d and tcp.DstPort <= %d and (tcp.Ack and tcp.Syn or tcp.Rst or tcp.Fin) and (%s))",
				portMin, portMax, tcpInPorts))
	}

	if len(dirBranches) == 0 {
		return ""
	}

	ifPrefix := ""
	if physIfIndex > 0 {
		ifPrefix = fmt.Sprintf("ifIdx == %d and ", physIfIndex)
	}

	lanExcludeOut := "outbound and (((ip.DstAddr < 127.0.0.1 or ip.DstAddr > 127.255.255.255) and (ip.DstAddr < 10.0.0.0 or ip.DstAddr > 10.255.255.255) and (ip.DstAddr < 192.168.0.0 or ip.DstAddr > 192.168.255.255) and (ip.DstAddr < 172.16.0.0 or ip.DstAddr > 172.31.255.255) and (ip.DstAddr < 169.254.0.0 or ip.DstAddr > 169.254.255.255) and (ip.DstAddr < 198.18.0.0 or ip.DstAddr > 198.19.255.255)) or ((ipv6.DstAddr > ::1) and (ipv6.DstAddr < 2001::0 or ipv6.DstAddr >= 2001:1::0) and (ipv6.DstAddr < fc00::0 or ipv6.DstAddr >= fe00::0) and (ipv6.DstAddr < fe80::0 or ipv6.DstAddr >= fec0::0) and (ipv6.DstAddr < ff00::0 or ipv6.DstAddr >= ffff::0)))"
	lanExcludeIn := "inbound and (((ip.SrcAddr < 127.0.0.1 or ip.SrcAddr > 127.255.255.255) and (ip.SrcAddr < 10.0.0.0 or ip.SrcAddr > 10.255.255.255) and (ip.SrcAddr < 192.168.0.0 or ip.SrcAddr > 192.168.255.255) and (ip.SrcAddr < 172.16.0.0 or ip.SrcAddr > 172.31.255.255) and (ip.SrcAddr < 169.254.0.0 or ip.SrcAddr > 169.254.255.255) and (ip.SrcAddr < 198.18.0.0 or ip.SrcAddr > 198.19.255.255)) or ((ipv6.SrcAddr > ::1) and (ipv6.SrcAddr < 2001::0 or ipv6.SrcAddr >= 2001:1::0) and (ipv6.SrcAddr < fc00::0 or ipv6.SrcAddr >= fe00::0) and (ipv6.SrcAddr < fe80::0 or ipv6.SrcAddr >= fec0::0) and (ipv6.SrcAddr < ff00::0 or ipv6.SrcAddr >= ffff::0)))"

	return fmt.Sprintf("!impostor and !loopback and %s(%s) and (%s or %s)",
		ifPrefix,
		strings.Join(dirBranches, " or "),
		lanExcludeOut,
		lanExcludeIn,
	)
}

func applyZapretRuntimeFilter(args []string, physIfIndex uint32, proxyOnly bool) []string {
	if !proxyOnly {
		if physIfIndex == 0 {
			return args
		}
		for _, a := range args {
			if strings.HasPrefix(strings.ToLower(a), "--wf-iface=") {
				return args
			}
		}
		return append([]string{fmt.Sprintf("--wf-iface=%d", physIfIndex)}, args...)
	}

	var tcpSpec, udpSpec string
	var rest []string
	for _, a := range args {
		lower := strings.ToLower(a)
		switch {
		case strings.HasPrefix(lower, "--wf-tcp="):
			tcpSpec = a[len("--wf-tcp="):]
		case strings.HasPrefix(lower, "--wf-tcp-out="):
			tcpSpec = a[len("--wf-tcp-out="):]
		case strings.HasPrefix(lower, "--wf-tcp-in="):
			if tcpSpec == "" {
				tcpSpec = a[len("--wf-tcp-in="):]
			}
		case strings.HasPrefix(lower, "--wf-udp="):
			udpSpec = a[len("--wf-udp="):]
		case strings.HasPrefix(lower, "--wf-udp-out="):
			udpSpec = a[len("--wf-udp-out="):]
		case strings.HasPrefix(lower, "--wf-udp-in="):
			if udpSpec == "" {
				udpSpec = a[len("--wf-udp-in="):]
			}
		case strings.HasPrefix(lower, "--wf-tcp-empty="),
			strings.HasPrefix(lower, "--wf-iface="),
			strings.HasPrefix(lower, "--wf-raw="),
			strings.HasPrefix(lower, "--wf-raw-part="):
		// replaced by scoped proxy --wf-raw filter
		default:
			rest = append(rest, a)
		}
	}

	if tcpSpec == "" {
		tcpSpec = "80,443"
	}
	if udpSpec == "" {
		udpSpec = "443"
	}

	rawFilter := BuildZapretProxyRawFilter(tcpSpec, udpSpec, physIfIndex, ZapretProxyPortMin, ZapretProxyPortMax)
	if rawFilter == "" {
		return args
	}
	return append([]string{"--wf-raw=" + rawFilter}, rest...)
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

func (z *zapretRunner) Start(customDir, strategy string, proxyOnly bool, logf func(level, msg string), onExit func(err error)) error {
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

	physIfIdx := DetectPhysicalIfIndex()
	args = applyZapretRuntimeFilter(args, physIfIdx, proxyOnly)

	cmd := exec.Command(exePath, args...)
	binWorkDir := filepath.Dir(exePath)
	if st, err := os.Stat(binWorkDir); err == nil && st.IsDir() {
		cmd.Dir = binWorkDir
	} else {
		cmd.Dir = info.ResolvedDir
	}
	configureHiddenCmd(cmd)

	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("запуск %s (%s): %w", filepath.Base(exePath), chosen, err)
	}

	done := make(chan struct{})
	z.mu.Lock()
	z.cmd = cmd
	z.done = done
	z.strategy = chosen
	z.dir = info.ResolvedDir
	z.mu.Unlock()

	if logf != nil {
		modeNote := "глобальный режим"
		if proxyOnly {
			modeNote = fmt.Sprintf("режим Прокси mihomo, порты %d-%d, IfIdx=%d", ZapretProxyPortMin, ZapretProxyPortMax, physIfIdx)
		} else if physIfIdx > 0 {
			modeNote = fmt.Sprintf("глобальный режим, физический IfIdx=%d", physIfIdx)
		}
		logf("INFO", fmt.Sprintf("[Zapret] Стратегия «%s» запущена скрыто (%s, PID %d, %s)", strings.TrimSuffix(chosen, ".bat"), filepath.Base(exePath), cmd.Process.Pid, modeNote))
	}

	go func(c *exec.Cmd, ch chan struct{}, buf *bytes.Buffer) {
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
			if waitErr != nil && buf != nil {
				outText := strings.TrimSpace(buf.String())
				if outText != "" {
					lines := strings.Split(strings.ReplaceAll(outText, "\r\n", "\n"), "\n")
					if len(lines) > 3 {
						lines = lines[len(lines)-3:]
					}
					waitErr = fmt.Errorf("%w (%s)", waitErr, strings.Join(lines, " | "))
				}
			}
			onExit(waitErr)
		}
	}(cmd, done, &outBuf)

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
