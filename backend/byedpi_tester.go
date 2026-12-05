package backend

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type byedpiTesterState struct {
	mu               sync.Mutex
	running          atomic.Bool
	cancel           context.CancelFunc
	summaries        map[string]ZapretStrategySummary
	reports          map[string]ZapretStrategyTestReport
	cachePath        string
	reportsCachePath string
}

var byedpiTester = &byedpiTesterState{
	summaries: make(map[string]ZapretStrategySummary),
	reports:   make(map[string]ZapretStrategyTestReport),
}

func (bt *byedpiTesterState) initCachePath(configDir string) {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	if bt.cachePath != "" || configDir == "" {
		return
	}
	bt.cachePath = filepath.Join(configDir, "byedpi_test_summaries.json")
	bt.reportsCachePath = filepath.Join(configDir, "byedpi_test_reports.json")
	if raw, err := os.ReadFile(bt.cachePath); err == nil {
		var loaded map[string]ZapretStrategySummary
		if json.Unmarshal(raw, &loaded) == nil && loaded != nil {
			bt.summaries = loaded
			recomputeBestStrategyLocked(bt.summaries)
		}
	}
	if raw, err := os.ReadFile(bt.reportsCachePath); err == nil {
		var loadedReports map[string]ZapretStrategyTestReport
		if json.Unmarshal(raw, &loadedReports) == nil && loadedReports != nil {
			bt.reports = loadedReports
			syncReportSummariesLocked(bt.summaries, bt.reports)
		}
	}
}

func (bt *byedpiTesterState) saveReport(rep ZapretStrategyTestReport) ZapretStrategyTestReport {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	if bt.summaries == nil {
		bt.summaries = make(map[string]ZapretStrategySummary)
	}
	if bt.reports == nil {
		bt.reports = make(map[string]ZapretStrategyTestReport)
	}
	bt.summaries[rep.Summary.Strategy] = rep.Summary
	recomputeBestStrategyLocked(bt.summaries)
	if updatedSummary, ok := bt.summaries[rep.Summary.Strategy]; ok {
		rep.Summary = updatedSummary
	}
	bt.reports[rep.Strategy] = rep
	syncReportSummariesLocked(bt.summaries, bt.reports)

	if bt.cachePath != "" {
		if data, err := json.MarshalIndent(bt.summaries, "", "  "); err == nil {
			_ = os.WriteFile(bt.cachePath, data, 0o644)
		}
	}
	if bt.reportsCachePath != "" {
		if data, err := json.MarshalIndent(bt.reports, "", "  "); err == nil {
			_ = os.WriteFile(bt.reportsCachePath, data, 0o644)
		}
	}
	return rep
}

func (bt *byedpiTesterState) getSummaries() map[string]ZapretStrategySummary {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	out := make(map[string]ZapretStrategySummary, len(bt.summaries))
	for k, v := range bt.summaries {
		out[k] = v
	}
	return out
}

func (bt *byedpiTesterState) getReports() map[string]ZapretStrategyTestReport {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	out := make(map[string]ZapretStrategyTestReport, len(bt.reports))
	for k, v := range bt.reports {
		if sm, ok := bt.summaries[k]; ok {
			v.Summary = sm
		}
		out[k] = v
	}
	return out
}

func (bt *byedpiTesterState) stop() {
	bt.mu.Lock()
	cancel := bt.cancel
	bt.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func probeHTTPViaDialerWithTLSBounds(ctx context.Context, d tunnelDialer, rawURL string, minTLS, maxTLS uint16, timeout time.Duration) string {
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
			return d.DialContext(cCtx, network, addr)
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

func measureTargetPingViaDialerMs(ctx context.Context, d tunnelDialer, host string, isURL bool, timeout time.Duration) int {
	host = strings.TrimSpace(host)
	if host == "" {
		return -1
	}
	ports := []string{"443", "80"}
	if !isURL {
		ports = []string{"53", "443"}
	}
	for _, port := range ports {
		addr := net.JoinHostPort(host, port)
		start := time.Now()
		pCtx, pCancel := context.WithTimeout(ctx, timeout)
		var conn net.Conn
		var err error
		if isURL {
			conn, err = d.DialContext(pCtx, "tcp", addr)
		} else {
			conn, err = dialDirectPhysical(pCtx, "tcp", addr)
		}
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

func checkSingleByeDPITarget(ctx context.Context, d tunnelDialer, t zapretTestTarget) ZapretTargetCheckResult {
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
			res.HTTPStatus = probeHTTPViaDialerWithTLSBounds(ctx, d, t.URL, tls.VersionTLS12, tls.VersionTLS13, 3800*time.Millisecond)
		}()
		go func() {
			defer wg.Done()
			res.TLS12 = probeHTTPViaDialerWithTLSBounds(ctx, d, t.URL, tls.VersionTLS12, tls.VersionTLS12, 3800*time.Millisecond)
		}()
		go func() {
			defer wg.Done()
			res.TLS13 = probeHTTPViaDialerWithTLSBounds(ctx, d, t.URL, tls.VersionTLS13, tls.VersionTLS13, 3800*time.Millisecond)
		}()
	}

	if t.PingTarget != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ms := measureTargetPingViaDialerMs(ctx, d, t.PingTarget, t.URL != "", 1600*time.Millisecond)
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

func runSingleByeDPIStrategyWithSNI(ctx context.Context, s AppSettings, preset ByeDPIStrategyPreset, sni string, forceSNI bool) (ZapretStrategyTestReport, error) {
	info := DiscoverByeDPI(s)
	sni = normalizeByeDPISNI(sni)
	report := ZapretStrategyTestReport{
		Strategy: preset.ID,
	}
	if preset.UsesSNI || forceSNI {
		report.TestedSNI = sni
	}
	if !info.Found || info.CiadpiPath == "" {
		err := fmt.Errorf("ciadpi.exe не найден — нажмите «Установить ByeDPI»")
		report.Error = err.Error()
		return report, err
	}

	rawArgs := preset.Args
	if forceSNI && !preset.UsesSNI {
		rawArgs = strings.TrimSpace(rawArgs) + " -n {sni} -Qr"
	}

	testPort := DefaultByeDPITesterPort
	cmd, outBuf, _, err := startByeDPIProcess(info.CiadpiPath, info.ResolvedDir, rawArgs, sni, testPort)
	if err != nil {
		report.Error = err.Error()
		return report, err
	}
	defer func() {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	socksAddr := fmt.Sprintf("127.0.0.1:%d", testPort)
	if !waitForLocalTCPPort(socksAddr, 1000*time.Millisecond) {
		errText := strings.TrimSpace(outBuf.String())
		if errText == "" {
			errText = "ciadpi.exe завершился сразу после запуска"
		}
		err := fmt.Errorf("ошибка запуска стратегии %s: %s", preset.Name, errText)
		report.Error = err.Error()
		return report, err
	}

	select {
	case <-ctx.Done():
		return report, ctx.Err()
	default:
	}

	dialer := byedpiSocksDialer{socksAddr: socksAddr}
	targets := loadZapretTargets(s.ZapretDir)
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
			results[idx] = checkSingleByeDPITarget(ctx, dialer, t)
		}(i, tgt)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return report, err
	}

	summary := ZapretStrategySummary{
		Strategy:  preset.ID,
		TestedAt:  time.Now().Format("15:04:05"),
		TestedSNI: report.TestedSNI,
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
	return report, nil
}

func isBetterByeDPIReport(cand, cur ZapretStrategyTestReport) bool {
	if cand.Summary.PassedChecks != cur.Summary.PassedChecks {
		return cand.Summary.PassedChecks > cur.Summary.PassedChecks
	}
	if cand.Summary.PassedChecks > 0 && cand.Summary.AvgPingMs > 0 {
		if cur.Summary.AvgPingMs <= 0 || cand.Summary.AvgPingMs < cur.Summary.AvgPingMs {
			return true
		}
	}
	return false
}

func normalizeCandidateSNIs(s AppSettings, candidateSNIs []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, raw := range candidateSNIs {
		v := strings.TrimSpace(strings.Trim(raw, "\"'"))
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		out = append(out, normalizeByeDPISNI(s.ByeDPISNI))
	}
	return out
}

func executeByeDPITests(app *App, presets []ByeDPIStrategyPreset, candidateSNIs []string, forceSNI bool) ([]ZapretStrategyTestReport, error) {
	if !byedpiTester.running.CompareAndSwap(false, true) {
		return nil, errors.New("тестирование стратегий ByeDPI уже запущено")
	}
	defer byedpiTester.running.Store(false)

	ctx, cancel := context.WithCancel(context.Background())
	byedpiTester.mu.Lock()
	byedpiTester.cancel = cancel
	byedpiTester.mu.Unlock()
	defer func() {
		cancel()
		byedpiTester.mu.Lock()
		byedpiTester.cancel = nil
		byedpiTester.mu.Unlock()
	}()

	s := app.store.LoadSettings()
	snis := normalizeCandidateSNIs(s, candidateSNIs)
	var reports []ZapretStrategyTestReport
	total := len(presets)
	for i, preset := range presets {
		if ctx.Err() != nil {
			break
		}

		snisForPreset := []string{snis[0]}
		if (preset.UsesSNI || forceSNI) && len(snis) > 1 {
			snisForPreset = snis
		}

		var bestRep ZapretStrategyTestReport
		var sniResults []ByeDPISNITestResult
		bestSNIIdx := 0

		for sniIdx, curSNI := range snisForPreset {
			if ctx.Err() != nil {
				break
			}
			phaseText := fmt.Sprintf("Тестирование %s (%d из %d)...", preset.Name, i+1, total)
			if len(snisForPreset) > 1 {
				phaseText = fmt.Sprintf("Тестирование %s · SNI %s (%d/%d) [стратегия %d из %d]...",
					preset.Name, curSNI, sniIdx+1, len(snisForPreset), i+1, total)
			}
			app.onBridgeEvent("byedpi_test_progress", ZapretTestProgress{
				Running:         true,
				CurrentStrategy: preset.ID,
				CurrentIndex:    i + 1,
				TotalStrategies: total,
				Phase:           phaseText,
			})

			rep, err := runSingleByeDPIStrategyWithSNI(ctx, s, preset, curSNI, forceSNI)
			if err != nil && errors.Is(err, context.Canceled) {
				break
			}

			sniResults = append(sniResults, ByeDPISNITestResult{
				SNI:          curSNI,
				PassedChecks: rep.Summary.PassedChecks,
				TotalChecks:  rep.Summary.TotalChecks,
				AvgPingMs:    rep.Summary.AvgPingMs,
				SuccessRate:  rep.Summary.SuccessRate,
			})

			if sniIdx == 0 || isBetterByeDPIReport(rep, bestRep) {
				bestRep = rep
				bestSNIIdx = sniIdx
			}
		}

		if ctx.Err() != nil {
			break
		}

		if len(sniResults) > 0 && bestSNIIdx >= 0 && bestSNIIdx < len(sniResults) {
			sniResults[bestSNIIdx].Best = true
			bestRep.SNIResults = sniResults
		}

		bestRep = byedpiTester.saveReport(bestRep)
		if latest, ok := byedpiTester.getSummaries()[bestRep.Strategy]; ok {
			bestRep.Summary = latest
		}

		sniNote := ""
		if bestRep.TestedSNI != "" {
			sniNote = fmt.Sprintf(", SNI: %s", bestRep.TestedSNI)
		}
		app.onBridgeEvent("log", "INFO", fmt.Sprintf("[ByeDPI Тест] %s: успешно %d/%d (%d%%), средний пинг %d мс%s",
			preset.Name, bestRep.Summary.PassedChecks, bestRep.Summary.TotalChecks, bestRep.Summary.SuccessRate, bestRep.Summary.AvgPingMs, sniNote))

		reports = append(reports, bestRep)
		repCopy := bestRep
		app.onBridgeEvent("byedpi_test_progress", ZapretTestProgress{
			Running:         i+1 < total,
			CurrentStrategy: preset.ID,
			CurrentIndex:    i + 1,
			TotalStrategies: total,
			Phase:           fmt.Sprintf("Завершено: %s (%d/%d%s)", preset.Name, bestRep.Summary.PassedChecks, bestRep.Summary.TotalChecks, sniNote),
			LastReport:      &repCopy,
		})
	}

	allSum := byedpiTester.getSummaries()
	for i := range reports {
		if sm, ok := allSum[reports[i].Strategy]; ok {
			reports[i].Summary = sm
		}
	}

	app.onBridgeEvent("byedpi_test_progress", ZapretTestProgress{
		Running:         false,
		CurrentIndex:    len(reports),
		TotalStrategies: total,
		Phase:           "Тестирование ByeDPI завершено",
	})
	return reports, nil
}
