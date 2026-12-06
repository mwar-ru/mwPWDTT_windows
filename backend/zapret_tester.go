package backend

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type zapretTestTarget struct {
	Name       string
	URL        string
	PingTarget string
}

var defaultZapretTargets = []zapretTestTarget{
	{Name: "Discord Main", URL: "https://discord.com", PingTarget: "discord.com"},
	{Name: "Discord Gateway", URL: "https://gateway.discord.gg", PingTarget: "gateway.discord.gg"},
	{Name: "Discord CDN", URL: "https://cdn.discordapp.com", PingTarget: "cdn.discordapp.com"},
	{Name: "Discord Updates", URL: "https://updates.discord.com", PingTarget: "updates.discord.com"},
	{Name: "YouTube Web", URL: "https://www.youtube.com", PingTarget: "www.youtube.com"},
	{Name: "YouTube Short", URL: "https://youtu.be", PingTarget: "youtu.be"},
	{Name: "YouTube Image", URL: "https://i.ytimg.com", PingTarget: "i.ytimg.com"},
	{Name: "YouTube Video Redirect", URL: "https://redirector.googlevideo.com", PingTarget: "redirector.googlevideo.com"},
	{Name: "Google Main", URL: "https://www.google.com", PingTarget: "www.google.com"},
	{Name: "Google Gstatic", URL: "https://www.gstatic.com", PingTarget: "www.gstatic.com"},
	{Name: "Cloudflare Web", URL: "https://www.cloudflare.com", PingTarget: "www.cloudflare.com"},
	{Name: "Cloudflare CDN", URL: "https://cdnjs.cloudflare.com", PingTarget: "cdnjs.cloudflare.com"},
	{Name: "Cloudflare DNS 1.1.1.1", PingTarget: "1.1.1.1"},
	{Name: "Cloudflare DNS 1.0.0.1", PingTarget: "1.0.0.1"},
	{Name: "Google DNS 8.8.8.8", PingTarget: "8.8.8.8"},
	{Name: "Google DNS 8.8.4.4", PingTarget: "8.8.4.4"},
	{Name: "Quad9 DNS 9.9.9.9", PingTarget: "9.9.9.9"},
}

func loadZapretTargets(zapretDir string) []zapretTestTarget {
	if zapretDir == "" {
		return defaultZapretTargets
	}
	targetsPath := filepath.Join(zapretDir, "utils", "targets.txt")
	raw, err := os.ReadFile(targetsPath)
	if err != nil {
		return defaultZapretTargets
	}

	var parsed []zapretTestTarget
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		name := strings.TrimSpace(k)
		val := strings.Trim(strings.TrimSpace(v), "\"'")
		if name == "" || val == "" {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(val), "PING:") {
			host := strings.TrimSpace(val[len("PING:"):])
			if host != "" {
				parsed = append(parsed, zapretTestTarget{Name: name, PingTarget: host})
			}
			continue
		}
		u, err := url.Parse(val)
		if err == nil && u.Host != "" {
			parsed = append(parsed, zapretTestTarget{
				Name:       name,
				URL:        val,
				PingTarget: u.Hostname(),
			})
		}
	}

	if len(parsed) == 0 {
		return defaultZapretTargets
	}
	return parsed
}

func classifyTLSOrHTTPErr(err error) string {
	if err == nil {
		return "OK"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "protocol version not supported"),
		strings.Contains(msg, "tls: server selected unsupported protocol"),
		strings.Contains(msg, "no supported versions"),
		strings.Contains(msg, "unsupported protocol"):
		return "UNSUP"
	case strings.Contains(msg, "x509:"),
		strings.Contains(msg, "certificate"):
		return "SSL"
	default:
		return "ERR"
	}
}

func probeHTTPWithTLSBounds(ctx context.Context, rawURL string, minTLS, maxTLS uint16, timeout time.Duration) string {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tlsCfg := &tls.Config{
		MinVersion: minTLS,
		MaxVersion: maxTLS,
	}

	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
			cCtx, cCancel := context.WithTimeout(dCtx, 2500*time.Millisecond)
			defer cCancel()
			return dialDirectPhysical(cCtx, network, addr)
		},
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodHead, rawURL, nil)
	if err != nil {
		return "ERR"
	}
	req.Header.Set("User-Agent", "curl/8.7.1")

	resp, err := client.Do(req)
	if err != nil {
		return classifyTLSOrHTTPErr(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode > 0 {
		return "OK"
	}
	return "ERR"
}

func measureTargetPingMs(ctx context.Context, host string, timeout time.Duration) int {
	host = strings.TrimSpace(host)
	if host == "" {
		return -1
	}
	ports := []string{"443", "53", "80"}
	for _, port := range ports {
		addr := net.JoinHostPort(host, port)
		start := time.Now()
		pCtx, pCancel := context.WithTimeout(ctx, timeout)
		conn, err := dialDirectPhysical(pCtx, "tcp", addr)
		pCancel()
		if err == nil {
			_ = conn.Close()
			ms := int(time.Since(start).Milliseconds())
			if ms < 1 {
				ms = 1
			}
			return ms
		}
	}
	return -1
}

func checkSingleZapretTarget(ctx context.Context, t zapretTestTarget) ZapretTargetCheckResult {
	res := ZapretTargetCheckResult{
		Name:       t.Name,
		URL:        t.URL,
		PingTarget: t.PingTarget,
		IsURL:      t.URL != "",
		PingMs:     -1,
		PingText:   "Таймаут",
	}

	var wg sync.WaitGroup
	if t.URL != "" {
		wg.Add(3)
		go func() {
			defer wg.Done()
			res.HTTPStatus = probeHTTPWithTLSBounds(ctx, t.URL, tls.VersionTLS12, tls.VersionTLS13, 4500*time.Millisecond)
		}()
		go func() {
			defer wg.Done()
			res.TLS12 = probeHTTPWithTLSBounds(ctx, t.URL, tls.VersionTLS12, tls.VersionTLS12, 4500*time.Millisecond)
		}()
		go func() {
			defer wg.Done()
			res.TLS13 = probeHTTPWithTLSBounds(ctx, t.URL, tls.VersionTLS13, tls.VersionTLS13, 4500*time.Millisecond)
		}()
	}

	if t.PingTarget != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ms := measureTargetPingMs(ctx, t.PingTarget, 1600*time.Millisecond)
			res.PingMs = ms
			if ms >= 0 {
				res.PingText = fmt.Sprintf("%d мс", ms)
			} else {
				res.PingText = "Таймаут"
			}
		}()
	}

	wg.Wait()

	if res.IsURL {
		for _, st := range []string{res.HTTPStatus, res.TLS12, res.TLS13} {
			if st == "UNSUP" {
				continue
			}
			res.Total++
			if st == "OK" {
				res.Passed++
			}
		}
	} else {
		res.Total = 1
		if res.PingMs >= 0 {
			res.Passed = 1
		}
	}
	return res
}

type zapretTesterState struct {
	mu               sync.Mutex
	running          atomic.Bool
	cancel           context.CancelFunc
	summaries        map[string]ZapretStrategySummary
	reports          map[string]ZapretStrategyTestReport
	cachePath        string
	reportsCachePath string
	store            *Store
}

var zapretTester = &zapretTesterState{
	summaries: make(map[string]ZapretStrategySummary),
	reports:   make(map[string]ZapretStrategyTestReport),
}

func cloneStrategySummaryMap(src map[string]ZapretStrategySummary) map[string]ZapretStrategySummary {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]ZapretStrategySummary, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func cloneStrategyReportMap(src map[string]ZapretStrategyTestReport) map[string]ZapretStrategyTestReport {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]ZapretStrategyTestReport, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (zt *zapretTesterState) initStore(store *Store) {
	if store == nil {
		return
	}
	zt.mu.Lock()
	alreadyInit := zt.store == store && zt.cachePath != ""
	if !alreadyInit {
		zt.store = store
	}
	zt.mu.Unlock()
	if alreadyInit {
		return
	}
	zt.initCachePath(store.Dir())
}

func (zt *zapretTesterState) initCachePath(configDir string) {
	zt.mu.Lock()
	if zt.cachePath != "" || configDir == "" {
		zt.mu.Unlock()
		return
	}
	zt.cachePath = filepath.Join(configDir, "zapret_test_summaries.json")
	zt.reportsCachePath = filepath.Join(configDir, "zapret_test_reports.json")
	store := zt.store
	zt.mu.Unlock()

	var cfgSummaries map[string]ZapretStrategySummary
	var cfgReports map[string]ZapretStrategyTestReport
	if store != nil {
		s := store.LoadSettings()
		if len(s.ZapretTestSummaries) > 0 {
			cfgSummaries = cloneStrategySummaryMap(s.ZapretTestSummaries)
		}
		if len(s.ZapretTestReports) > 0 {
			cfgReports = cloneStrategyReportMap(s.ZapretTestReports)
		}
	}

	zt.mu.Lock()
	migratedFromLegacy := false
	if len(cfgSummaries) > 0 {
		zt.summaries = cfgSummaries
		recomputeBestStrategyLocked(zt.summaries)
	} else if raw, err := os.ReadFile(zt.cachePath); err == nil {
		var loaded map[string]ZapretStrategySummary
		if json.Unmarshal(raw, &loaded) == nil && len(loaded) > 0 {
			zt.summaries = loaded
			recomputeBestStrategyLocked(zt.summaries)
			migratedFromLegacy = true
		}
	}

	if len(cfgReports) > 0 {
		zt.reports = cfgReports
		syncReportSummariesLocked(zt.summaries, zt.reports)
	} else if raw, err := os.ReadFile(zt.reportsCachePath); err == nil {
		var loadedReports map[string]ZapretStrategyTestReport
		if json.Unmarshal(raw, &loadedReports) == nil && len(loadedReports) > 0 {
			zt.reports = loadedReports
			if len(zt.summaries) == 0 {
				zt.summaries = make(map[string]ZapretStrategySummary, len(loadedReports))
				for k, r := range loadedReports {
					zt.summaries[k] = r.Summary
				}
				recomputeBestStrategyLocked(zt.summaries)
			}
			syncReportSummariesLocked(zt.summaries, zt.reports)
			migratedFromLegacy = true
		}
	}
	sumSnap := cloneStrategySummaryMap(zt.summaries)
	repSnap := cloneStrategyReportMap(zt.reports)
	zt.mu.Unlock()

	if migratedFromLegacy && store != nil {
		_ = store.UpdateSettings(func(s *AppSettings) {
			if len(sumSnap) > 0 {
				s.ZapretTestSummaries = sumSnap
			}
			if len(repSnap) > 0 {
				s.ZapretTestReports = repSnap
			}
		})
	}
}

func syncReportSummariesLocked(summaries map[string]ZapretStrategySummary, reports map[string]ZapretStrategyTestReport) {
	for k, rep := range reports {
		if sm, ok := summaries[k]; ok {
			rep.Summary = sm
			reports[k] = rep
		}
	}
}

func recomputeBestStrategyLocked(m map[string]ZapretStrategySummary) {
	bestKey := ""
	bestPassed := -1
	bestPing := 999999

	for k, s := range m {
		s.Best = false
		m[k] = s
		if s.PassedChecks <= 0 {
			continue
		}
		pingScore := s.AvgPingMs
		if pingScore <= 0 {
			pingScore = 999999
		}
		if s.PassedChecks > bestPassed || (s.PassedChecks == bestPassed && pingScore < bestPing) {
			bestPassed = s.PassedChecks
			bestPing = pingScore
			bestKey = k
		}
	}
	if bestKey != "" {
		s := m[bestKey]
		s.Best = true
		m[bestKey] = s
	}
}

func (zt *zapretTesterState) persistToStore(sumSnap map[string]ZapretStrategySummary, repSnap map[string]ZapretStrategyTestReport) {
	zt.mu.Lock()
	store := zt.store
	zt.mu.Unlock()
	if store == nil {
		return
	}
	_ = store.UpdateSettings(func(s *AppSettings) {
		if len(sumSnap) > 0 {
			s.ZapretTestSummaries = sumSnap
		}
		if len(repSnap) > 0 {
			s.ZapretTestReports = repSnap
		}
	})
}

func (zt *zapretTesterState) saveReport(rep ZapretStrategyTestReport) ZapretStrategyTestReport {
	zt.mu.Lock()
	if zt.summaries == nil {
		zt.summaries = make(map[string]ZapretStrategySummary)
	}
	if zt.reports == nil {
		zt.reports = make(map[string]ZapretStrategyTestReport)
	}
	zt.summaries[rep.Summary.Strategy] = rep.Summary
	recomputeBestStrategyLocked(zt.summaries)
	if updatedSummary, ok := zt.summaries[rep.Summary.Strategy]; ok {
		rep.Summary = updatedSummary
	}
	zt.reports[rep.Strategy] = rep
	syncReportSummariesLocked(zt.summaries, zt.reports)

	if zt.cachePath != "" {
		if data, err := json.MarshalIndent(zt.summaries, "", "  "); err == nil {
			_ = os.WriteFile(zt.cachePath, data, 0o644)
		}
	}
	if zt.reportsCachePath != "" {
		if data, err := json.MarshalIndent(zt.reports, "", "  "); err == nil {
			_ = os.WriteFile(zt.reportsCachePath, data, 0o644)
		}
	}
	sumSnap := cloneStrategySummaryMap(zt.summaries)
	repSnap := cloneStrategyReportMap(zt.reports)
	zt.mu.Unlock()

	zt.persistToStore(sumSnap, repSnap)
	return rep
}

func (zt *zapretTesterState) saveSummary(s ZapretStrategySummary) {
	zt.mu.Lock()
	if zt.summaries == nil {
		zt.summaries = make(map[string]ZapretStrategySummary)
	}
	zt.summaries[s.Strategy] = s
	recomputeBestStrategyLocked(zt.summaries)
	syncReportSummariesLocked(zt.summaries, zt.reports)
	if zt.cachePath != "" {
		if data, err := json.MarshalIndent(zt.summaries, "", "  "); err == nil {
			_ = os.WriteFile(zt.cachePath, data, 0o644)
		}
	}
	sumSnap := cloneStrategySummaryMap(zt.summaries)
	repSnap := cloneStrategyReportMap(zt.reports)
	zt.mu.Unlock()

	zt.persistToStore(sumSnap, repSnap)
}

func (zt *zapretTesterState) getSummaries() map[string]ZapretStrategySummary {
	zt.mu.Lock()
	defer zt.mu.Unlock()
	out := make(map[string]ZapretStrategySummary, len(zt.summaries))
	for k, v := range zt.summaries {
		out[k] = v
	}
	return out
}

func (zt *zapretTesterState) getReports() map[string]ZapretStrategyTestReport {
	zt.mu.Lock()
	defer zt.mu.Unlock()
	out := make(map[string]ZapretStrategyTestReport, len(zt.reports))
	for k, v := range zt.reports {
		if sm, ok := zt.summaries[k]; ok {
			v.Summary = sm
		}
		out[k] = v
	}
	return out
}

func (zt *zapretTesterState) stop() {
	zt.mu.Lock()
	cancel := zt.cancel
	zt.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func runSingleZapretStrategyTest(ctx context.Context, customDir, strategy string, logf func(level, msg string)) (ZapretStrategyTestReport, error) {
	info := DiscoverZapret(customDir, strategy)
	if !info.Found || info.ResolvedDir == "" {
		return ZapretStrategyTestReport{Strategy: strategy}, fmt.Errorf("папка Zapret не найдена")
	}

	chosen := pickZapretStrategy(info.Strategies, strategy)
	report := ZapretStrategyTestReport{
		Strategy: chosen,
	}

	if err := zapret.Start(customDir, chosen, false, nil, nil); err != nil {
		report.Error = err.Error()
		return report, err
	}
	defer zapret.Stop()

	select {
	case <-ctx.Done():
		return report, ctx.Err()
	case <-time.After(900 * time.Millisecond):
	}

	if !zapret.IsRunning() {
		err := fmt.Errorf("стратегия %s завершилась сразу после старта", chosen)
		report.Error = err.Error()
		return report, err
	}

	targets := loadZapretTargets(info.ResolvedDir)
	results := make([]ZapretTargetCheckResult, len(targets))

	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t zapretTestTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			results[idx] = checkSingleZapretTarget(ctx, t)
		}(i, tgt)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return report, err
	}

	summary := ZapretStrategySummary{
		Strategy: chosen,
		TestedAt: time.Now().Format("15:04:05"),
	}

	var pingSum, pingCount int
	for _, r := range results {
		summary.PassedChecks += r.Passed
		summary.TotalChecks += r.Total
		if r.IsURL {
			for _, st := range []string{r.HTTPStatus, r.TLS12, r.TLS13} {
				switch st {
				case "OK":
					summary.HttpOK++
				case "UNSUP":
					summary.HttpUnsup++
				default:
					summary.HttpErr++
				}
			}
		}
		if r.PingMs >= 0 {
			summary.PingOK++
			pingSum += r.PingMs
			pingCount++
		} else {
			summary.PingFail++
		}
	}

	if pingCount > 0 {
		summary.AvgPingMs = pingSum / pingCount
	}
	if summary.TotalChecks > 0 {
		summary.SuccessRate = (summary.PassedChecks * 100) / summary.TotalChecks
	}

	report.Targets = results
	report.Summary = summary
	report = zapretTester.saveReport(report)

	if logf != nil {
		logf("INFO", fmt.Sprintf("[Zapret Тест] %s: успешно %d/%d (%d%%), средний пинг %d мс",
			strings.TrimSuffix(chosen, ".bat"), report.Summary.PassedChecks, report.Summary.TotalChecks, report.Summary.SuccessRate, report.Summary.AvgPingMs))
	}
	return report, nil
}

func executeZapretTests(app *App, strategies []string) ([]ZapretStrategyTestReport, error) {
	if !zapretTester.running.CompareAndSwap(false, true) {
		return nil, errors.New("тестирование стратегий уже запущено")
	}
	defer zapretTester.running.Store(false)

	ordered := append([]string(nil), strategies...)
	sortZapretStrategies(ordered)
	strategies = ordered

	ctx, cancel := context.WithCancel(context.Background())
	zapretTester.mu.Lock()
	zapretTester.cancel = cancel
	zapretTester.mu.Unlock()
	defer func() {
		cancel()
		zapretTester.mu.Lock()
		zapretTester.cancel = nil
		zapretTester.mu.Unlock()
	}()

	s := app.store.LoadSettings()
	wasZapret := app.bridge != nil && app.bridge.IsZapretActive()
	var lastParams ConnectParams
	if app.bridge != nil {
		lastParams = app.bridge.LastParams()
	}
	if wasZapret {
		app.bridge.Disconnect()
	}
	defer func() {
		if wasZapret && app.bridge != nil {
			cur := app.store.LoadSettings()
			lastParams.Mode = "zapret"
			lastParams.ZapretDir = cur.ZapretDir
			if cur.ZapretStrategy != "" {
				lastParams.ZapretStrategy = cur.ZapretStrategy
			}
			_ = app.bridge.Connect(lastParams)
		}
	}()

	var reports []ZapretStrategyTestReport
	total := len(strategies)
	for i, st := range strategies {
		if ctx.Err() != nil {
			break
		}
		app.onBridgeEvent("zapret_test_progress", ZapretTestProgress{
			Running:         true,
			CurrentStrategy: st,
			CurrentIndex:    i + 1,
			TotalStrategies: total,
			Phase:           fmt.Sprintf("Тестирование %s (%d из %d)...", strings.TrimSuffix(st, ".bat"), i+1, total),
		})

		rep, err := runSingleZapretStrategyTest(ctx, s.ZapretDir, st, func(level, msg string) {
			app.onBridgeEvent("log", level, msg)
		})
		if err != nil && errors.Is(err, context.Canceled) {
			break
		}
		if latest, ok := zapretTester.getSummaries()[rep.Strategy]; ok {
			rep.Summary = latest
		}
		reports = append(reports, rep)
		repCopy := rep
		app.onBridgeEvent("zapret_test_progress", ZapretTestProgress{
			Running:         i+1 < total,
			CurrentStrategy: st,
			CurrentIndex:    i + 1,
			TotalStrategies: total,
			Phase:           fmt.Sprintf("Завершено: %s (%d/%d)", strings.TrimSuffix(st, ".bat"), rep.Summary.PassedChecks, rep.Summary.TotalChecks),
			LastReport:      &repCopy,
		})
	}

	allSum := zapretTester.getSummaries()
	for i := range reports {
		if sm, ok := allSum[reports[i].Strategy]; ok {
			reports[i].Summary = sm
		}
	}

	app.onBridgeEvent("zapret_test_progress", ZapretTestProgress{
		Running:         false,
		CurrentIndex:    len(reports),
		TotalStrategies: total,
		Phase:           "Тестирование завершено",
	})
	return reports, nil
}
