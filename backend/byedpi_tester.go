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
	sniSummaries     map[string]ByeDPISNITestResult
	cachePath        string
	reportsCachePath string
	store            *Store
}

var byedpiTester = &byedpiTesterState{
	summaries:    make(map[string]ZapretStrategySummary),
	reports:      make(map[string]ZapretStrategyTestReport),
	sniSummaries: make(map[string]ByeDPISNITestResult),
}

func cloneSNISummaryMap(src map[string]ByeDPISNITestResult) map[string]ByeDPISNITestResult {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]ByeDPISNITestResult, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func isBetterSNITestResult(cand, cur ByeDPISNITestResult) bool {
	if cand.PassedChecks != cur.PassedChecks {
		return cand.PassedChecks > cur.PassedChecks
	}
	if cand.SuccessRate != cur.SuccessRate {
		return cand.SuccessRate > cur.SuccessRate
	}
	if cand.PassedChecks > 0 && cand.AvgPingMs > 0 {
		if cur.AvgPingMs <= 0 || cand.AvgPingMs < cur.AvgPingMs {
			return true
		}
	}
	return false
}

func recomputeBestSNILocked(m map[string]ByeDPISNITestResult) {
	bestKey := ""
	var bestVal ByeDPISNITestResult

	for k, s := range m {
		s.Best = false
		m[k] = s
		if s.PassedChecks <= 0 {
			continue
		}
		if bestKey == "" || isBetterSNITestResult(s, bestVal) {
			bestKey = k
			bestVal = s
		}
	}
	if bestKey != "" {
		s := m[bestKey]
		s.Best = true
		m[bestKey] = s
	}
}

func seedSNISummariesFromReportsLocked(sniMap map[string]ByeDPISNITestResult, reports map[string]ZapretStrategyTestReport, summaries map[string]ZapretStrategySummary) bool {
	seeded := false
	for stratID, rep := range reports {
		for _, sr := range rep.SNIResults {
			sni := strings.TrimSpace(sr.SNI)
			if sni == "" || sr.TotalChecks <= 0 {
				continue
			}
			cand := sr
			cand.SNI = sni
			if cand.Strategy == "" {
				cand.Strategy = stratID
			}
			if cand.TestedAt == "" {
				cand.TestedAt = rep.Summary.TestedAt
			}
			prev, exists := sniMap[sni]
			if !exists || isBetterSNITestResult(cand, prev) {
				sniMap[sni] = cand
				seeded = true
			}
		}
		if len(rep.SNIResults) == 0 && strings.TrimSpace(rep.TestedSNI) != "" && rep.Summary.TotalChecks > 0 {
			sni := strings.TrimSpace(rep.TestedSNI)
			cand := ByeDPISNITestResult{
				SNI:          sni,
				PassedChecks: rep.Summary.PassedChecks,
				TotalChecks:  rep.Summary.TotalChecks,
				AvgPingMs:    rep.Summary.AvgPingMs,
				SuccessRate:  rep.Summary.SuccessRate,
				Strategy:     stratID,
				TestedAt:     rep.Summary.TestedAt,
			}
			prev, exists := sniMap[sni]
			if !exists || isBetterSNITestResult(cand, prev) {
				sniMap[sni] = cand
				seeded = true
			}
		}
	}
	for stratID, sm := range summaries {
		sni := strings.TrimSpace(sm.TestedSNI)
		if sni == "" || sm.TotalChecks <= 0 {
			continue
		}
		cand := ByeDPISNITestResult{
			SNI:          sni,
			PassedChecks: sm.PassedChecks,
			TotalChecks:  sm.TotalChecks,
			AvgPingMs:    sm.AvgPingMs,
			SuccessRate:  sm.SuccessRate,
			Strategy:     stratID,
			TestedAt:     sm.TestedAt,
		}
		prev, exists := sniMap[sni]
		if !exists || isBetterSNITestResult(cand, prev) {
			sniMap[sni] = cand
			seeded = true
		}
	}
	if seeded {
		recomputeBestSNILocked(sniMap)
	}
	return seeded
}

func (bt *byedpiTesterState) initStore(store *Store) {
	if store == nil {
		return
	}
	bt.mu.Lock()
	alreadyInit := bt.store == store && bt.cachePath != ""
	if !alreadyInit {
		bt.store = store
	}
	bt.mu.Unlock()
	if alreadyInit {
		return
	}
	bt.initCachePath(store.Dir())
}

func (bt *byedpiTesterState) initCachePath(configDir string) {
	bt.mu.Lock()
	if bt.cachePath != "" || configDir == "" {
		bt.mu.Unlock()
		return
	}
	bt.cachePath = filepath.Join(configDir, "byedpi_test_summaries.json")
	bt.reportsCachePath = filepath.Join(configDir, "byedpi_test_reports.json")
	store := bt.store
	bt.mu.Unlock()

	var cfgSummaries map[string]ZapretStrategySummary
	var cfgReports map[string]ZapretStrategyTestReport
	var cfgSNISummaries map[string]ByeDPISNITestResult
	if store != nil {
		s := store.LoadSettings()
		if len(s.ByeDPITestSummaries) > 0 {
			cfgSummaries = cloneStrategySummaryMap(s.ByeDPITestSummaries)
		}
		if len(s.ByeDPITestReports) > 0 {
			cfgReports = cloneStrategyReportMap(s.ByeDPITestReports)
		}
		if len(s.ByeDPISNITestSummaries) > 0 {
			cfgSNISummaries = cloneSNISummaryMap(s.ByeDPISNITestSummaries)
		}
	}

	bt.mu.Lock()
	migrated := false
	if len(cfgSummaries) > 0 {
		bt.summaries = cfgSummaries
		recomputeBestStrategyLocked(bt.summaries)
	} else if raw, err := os.ReadFile(bt.cachePath); err == nil {
		var loaded map[string]ZapretStrategySummary
		if json.Unmarshal(raw, &loaded) == nil && len(loaded) > 0 {
			bt.summaries = loaded
			recomputeBestStrategyLocked(bt.summaries)
			migrated = true
		}
	}

	if len(cfgReports) > 0 {
		bt.reports = cfgReports
		syncReportSummariesLocked(bt.summaries, bt.reports)
	} else if raw, err := os.ReadFile(bt.reportsCachePath); err == nil {
		var loadedReports map[string]ZapretStrategyTestReport
		if json.Unmarshal(raw, &loadedReports) == nil && len(loadedReports) > 0 {
			bt.reports = loadedReports
			if len(bt.summaries) == 0 {
				bt.summaries = make(map[string]ZapretStrategySummary, len(loadedReports))
				for k, r := range loadedReports {
					bt.summaries[k] = r.Summary
				}
				recomputeBestStrategyLocked(bt.summaries)
			}
			syncReportSummariesLocked(bt.summaries, bt.reports)
			migrated = true
		}
	}

	if len(cfgSNISummaries) > 0 {
		bt.sniSummaries = cfgSNISummaries
		recomputeBestSNILocked(bt.sniSummaries)
	} else {
		if bt.sniSummaries == nil {
			bt.sniSummaries = make(map[string]ByeDPISNITestResult)
		}
		if seedSNISummariesFromReportsLocked(bt.sniSummaries, bt.reports, bt.summaries) {
			migrated = true
		}
	}

	sumSnap := cloneStrategySummaryMap(bt.summaries)
	repSnap := cloneStrategyReportMap(bt.reports)
	sniSnap := cloneSNISummaryMap(bt.sniSummaries)
	bt.mu.Unlock()

	if migrated && store != nil {
		_ = store.UpdateSettings(func(s *AppSettings) {
			if len(sumSnap) > 0 {
				s.ByeDPITestSummaries = sumSnap
			}
			if len(repSnap) > 0 {
				s.ByeDPITestReports = repSnap
			}
			if len(sniSnap) > 0 {
				s.ByeDPISNITestSummaries = sniSnap
			}
		})
	}
}

func (bt *byedpiTesterState) persistToStore(sumSnap map[string]ZapretStrategySummary, repSnap map[string]ZapretStrategyTestReport, sniSnap map[string]ByeDPISNITestResult) {
	bt.mu.Lock()
	store := bt.store
	bt.mu.Unlock()
	if store == nil {
		return
	}
	_ = store.UpdateSettings(func(s *AppSettings) {
		if len(sumSnap) > 0 {
			s.ByeDPITestSummaries = sumSnap
		}
		if len(repSnap) > 0 {
			s.ByeDPITestReports = repSnap
		}
		if len(sniSnap) > 0 {
			s.ByeDPISNITestSummaries = sniSnap
		}
	})
}

func (bt *byedpiTesterState) saveSNIResult(res ByeDPISNITestResult) {
	sni := strings.TrimSpace(res.SNI)
	if sni == "" || res.TotalChecks <= 0 {
		return
	}
	res.SNI = sni
	bt.mu.Lock()
	if bt.sniSummaries == nil {
		bt.sniSummaries = make(map[string]ByeDPISNITestResult)
	}
	bt.sniSummaries[sni] = res
	recomputeBestSNILocked(bt.sniSummaries)
	sumSnap := cloneStrategySummaryMap(bt.summaries)
	repSnap := cloneStrategyReportMap(bt.reports)
	sniSnap := cloneSNISummaryMap(bt.sniSummaries)
	bt.mu.Unlock()

	bt.persistToStore(sumSnap, repSnap, sniSnap)
}

func (bt *byedpiTesterState) saveReport(rep ZapretStrategyTestReport) ZapretStrategyTestReport {
	bt.mu.Lock()
	if bt.summaries == nil {
		bt.summaries = make(map[string]ZapretStrategySummary)
	}
	if bt.reports == nil {
		bt.reports = make(map[string]ZapretStrategyTestReport)
	}
	if bt.sniSummaries == nil {
		bt.sniSummaries = make(map[string]ByeDPISNITestResult)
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
	sumSnap := cloneStrategySummaryMap(bt.summaries)
	repSnap := cloneStrategyReportMap(bt.reports)
	sniSnap := cloneSNISummaryMap(bt.sniSummaries)
	bt.mu.Unlock()

	bt.persistToStore(sumSnap, repSnap, sniSnap)
	return rep
}

func (bt *byedpiTesterState) saveSummary(s ZapretStrategySummary) {
	bt.mu.Lock()
	if bt.summaries == nil {
		bt.summaries = make(map[string]ZapretStrategySummary)
	}
	bt.summaries[s.Strategy] = s
	recomputeBestStrategyLocked(bt.summaries)
	syncReportSummariesLocked(bt.summaries, bt.reports)
	if bt.cachePath != "" {
		if data, err := json.MarshalIndent(bt.summaries, "", "  "); err == nil {
			_ = os.WriteFile(bt.cachePath, data, 0o644)
		}
	}
	sumSnap := cloneStrategySummaryMap(bt.summaries)
	repSnap := cloneStrategyReportMap(bt.reports)
	sniSnap := cloneSNISummaryMap(bt.sniSummaries)
	bt.mu.Unlock()

	bt.persistToStore(sumSnap, repSnap, sniSnap)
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

func (bt *byedpiTesterState) getSNISummaries() map[string]ByeDPISNITestResult {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	out := make(map[string]ByeDPISNITestResult, len(bt.sniSummaries))
	for k, v := range bt.sniSummaries {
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

func measureByeDPIStrategySpeedMbps(ctx context.Context, s AppSettings, preset ByeDPIStrategyPreset, sni string, forceSNI bool) (float64, error) {
	info := DiscoverByeDPI(s)
	if !info.Found || info.CiadpiPath == "" {
		return 0, fmt.Errorf("ciadpi.exe не найден")
	}
	sni = normalizeByeDPISNI(sni)
	rawArgs := preset.Args
	if forceSNI && !preset.UsesSNI {
		rawArgs = strings.TrimSpace(rawArgs) + " -n {sni} -Qr"
	}

	testPort := DefaultByeDPITesterPort
	cmd, _, _, err := startByeDPIProcess(info.CiadpiPath, info.ResolvedDir, rawArgs, sni, testPort)
	if err != nil {
		return 0, err
	}
	defer func() {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	socksAddr := fmt.Sprintf("127.0.0.1:%d", testPort)
	if !waitForLocalTCPPort(socksAddr, 1000*time.Millisecond) {
		return 0, fmt.Errorf("ciadpi.exe завершился сразу после запуска")
	}

	dialer := byedpiSocksDialer{socksAddr: socksAddr}
	return measureDownloadSpeedMbps(ctx, dialer.DialContext), nil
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
	runBestBySNI := make(map[string]ByeDPISNITestResult)
	presetByID := make(map[string]ByeDPIStrategyPreset, len(presets))
	for _, p := range presets {
		presetByID[p.ID] = p
	}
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

			sniRes := ByeDPISNITestResult{
				SNI:          curSNI,
				PassedChecks: rep.Summary.PassedChecks,
				TotalChecks:  rep.Summary.TotalChecks,
				AvgPingMs:    rep.Summary.AvgPingMs,
				SuccessRate:  rep.Summary.SuccessRate,
				Strategy:     preset.ID,
				TestedAt:     rep.Summary.TestedAt,
			}
			sniResults = append(sniResults, sniRes)

			if (preset.UsesSNI || forceSNI) && sniRes.TotalChecks > 0 {
				sniKey := strings.ToLower(strings.TrimSpace(curSNI))
				prevInRun, seenInRun := runBestBySNI[sniKey]
				if !seenInRun || isBetterSNITestResult(sniRes, prevInRun) {
					runBestBySNI[sniKey] = sniRes
					byedpiTester.saveSNIResult(sniRes)
				}
			}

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
			Running:         true,
			CurrentStrategy: preset.ID,
			CurrentIndex:    i + 1,
			TotalStrategies: total,
			Phase:           fmt.Sprintf("Завершено: %s (%d/%d%s)", preset.Name, bestRep.Summary.PassedChecks, bestRep.Summary.TotalChecks, sniNote),
			LastReport:      &repCopy,
		})
	}

	if ctx.Err() == nil && len(reports) > 0 {
		curSettings := app.store.LoadSettings()
		topN := normalizeSpeedTestTopN(curSettings.ByeDPISpeedTestTopN)
		topIndices := selectTopReportIndicesForSpeedTest(reports, topN)
		totalSpeed := len(topIndices)
		for rankIdx, repIdx := range topIndices {
			if ctx.Err() != nil {
				break
			}
			rep := reports[repIdx]
			preset, ok := presetByID[rep.Strategy]
			if !ok {
				continue
			}
			app.onBridgeEvent("byedpi_test_progress", ZapretTestProgress{
				Running:         true,
				CurrentStrategy: preset.ID,
				CurrentIndex:    rankIdx + 1,
				TotalStrategies: totalSpeed,
				Phase:           fmt.Sprintf("Замер скорости ТОП-%d (%d из %d): %s...", totalSpeed, rankIdx+1, totalSpeed, preset.Name),
			})

			speedSNI := rep.TestedSNI
			if speedSNI == "" && len(snis) > 0 {
				speedSNI = snis[0]
			}
			speedMbps, err := measureByeDPIStrategySpeedMbps(ctx, s, preset, speedSNI, forceSNI)
			if err != nil && errors.Is(err, context.Canceled) {
				break
			}
			rep.Summary.SpeedMbps = speedMbps
			rep = byedpiTester.saveReport(rep)
			reports[repIdx] = rep

			sniNote := ""
			if rep.TestedSNI != "" {
				sniNote = fmt.Sprintf(", SNI: %s", rep.TestedSNI)
			}
			app.onBridgeEvent("log", "INFO", fmt.Sprintf("[ByeDPI Скорость] %s (ТОП %d/%d): ↓ %.1f Мбит/с (успешно %d/%d, пинг %d мс%s)",
				preset.Name, rankIdx+1, totalSpeed, speedMbps, rep.Summary.PassedChecks, rep.Summary.TotalChecks, rep.Summary.AvgPingMs, sniNote))

			repCopy := rep
			app.onBridgeEvent("byedpi_test_progress", ZapretTestProgress{
				Running:         rankIdx+1 < totalSpeed,
				CurrentStrategy: preset.ID,
				CurrentIndex:    rankIdx + 1,
				TotalStrategies: totalSpeed,
				Phase:           fmt.Sprintf("Скорость %s: ↓ %.1f Мбит/с (%d из %d)", preset.Name, speedMbps, rankIdx+1, totalSpeed),
				LastReport:      &repCopy,
			})
		}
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
		Phase:           "Тестирование и замер скорости ByeDPI завершены",
	})
	return reports, nil
}
