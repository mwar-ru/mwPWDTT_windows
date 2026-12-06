import { describe, it, expect } from 'vitest';
import {
  DEFAULT_SPEED_TEST_TOP_N,
  normalizeSpeedTestTopN,
  formatZapretStrategyLabel,
  formatByeDPIStrategyLabel,
  resolveEffectiveSortMode,
  nextSortMode,
  sortZapretStrategiesByMode,
  sortByeDPIStrategiesByMode,
  sortByeDPISnisByMode,
  type ByeDPIStrategyPreset,
  type ZapretStrategySummary,
  type ByeDPISNITestResult,
} from '../lib/types';

describe('strategy and SNI sorting modes', () => {
  it('normalizes speed test top N with default 5 and bounds 1..100', () => {
    expect(DEFAULT_SPEED_TEST_TOP_N).toBe(5);
    expect(normalizeSpeedTestTopN(undefined)).toBe(5);
    expect(normalizeSpeedTestTopN(0)).toBe(5);
    expect(normalizeSpeedTestTopN(-3)).toBe(5);
    expect(normalizeSpeedTestTopN(3)).toBe(3);
    expect(normalizeSpeedTestTopN(5)).toBe(5);
    expect(normalizeSpeedTestTopN(10)).toBe(10);
    expect(normalizeSpeedTestTopN(15)).toBe(15);
    expect(normalizeSpeedTestTopN(250)).toBe(100);
  });

  it('includes measured speedMbps in Zapret and ByeDPI strategy labels and sorting', () => {
    const summaries: Record<string, ZapretStrategySummary> = {
      'general.bat': {
        strategy: 'general.bat',
        passedChecks: 16,
        totalChecks: 16,
        httpOk: 4,
        httpErr: 0,
        httpUnsup: 0,
        pingOk: 4,
        pingFail: 0,
        avgPingMs: 35,
        successRate: 100,
        speedMbps: 12.4,
        testedAt: '2026-12-06',
      },
      'general (ALT).bat': {
        strategy: 'general (ALT).bat',
        passedChecks: 16,
        totalChecks: 16,
        httpOk: 4,
        httpErr: 0,
        httpUnsup: 0,
        pingOk: 4,
        pingFail: 0,
        avgPingMs: 38,
        successRate: 100,
        speedMbps: 48.6,
        testedAt: '2026-12-06',
        best: true,
      },
    };

    expect(formatZapretStrategyLabel('general (ALT).bat', summaries, true)).toBe(
      '★ general (ALT) — ✓ 16/16 · 38 мс · ↓ 48.6 Мбит/с',
    );
    expect(
      sortZapretStrategiesByMode(['general.bat', 'general (ALT).bat'], 'test', summaries),
    ).toEqual(['general (ALT).bat', 'general.bat']);

    const preset: ByeDPIStrategyPreset = {
      id: 'bbdpi_05',
      name: 'BBDPI #05',
      args: '-n {sni}',
      usesSni: true,
    };
    const byedpiSum: Record<string, ZapretStrategySummary> = {
      bbdpi_05: {
        strategy: 'bbdpi_05',
        passedChecks: 16,
        totalChecks: 16,
        httpOk: 4,
        httpErr: 0,
        httpUnsup: 0,
        pingOk: 4,
        pingFail: 0,
        avgPingMs: 28,
        successRate: 100,
        speedMbps: 64.2,
        testedAt: '2026-12-06',
        testedSni: 'gosuslugi.ru',
        best: true,
      },
    };
    expect(formatByeDPIStrategyLabel(preset, byedpiSum)).toBe(
      '★ BBDPI #05 [SNI] — ✓ 16/16 · 28 мс · ↓ 64.2 Мбит/с · SNI:gosuslugi.ru',
    );
  });

  it('defaults to test sort when test results exist and no explicit sort is saved', () => {
    expect(resolveEffectiveSortMode(undefined, false)).toBe('default');
    expect(resolveEffectiveSortMode(undefined, true)).toBe('test');
    expect(resolveEffectiveSortMode('', true)).toBe('test');
    expect(resolveEffectiveSortMode('default', true)).toBe('default');
    expect(resolveEffectiveSortMode('alpha', true)).toBe('alpha');
    expect(resolveEffectiveSortMode('test', false)).toBe('test');
  });

  it('cycles through default -> alpha -> test -> default', () => {
    expect(nextSortMode('default')).toBe('alpha');
    expect(nextSortMode('alpha')).toBe('test');
    expect(nextSortMode('test')).toBe('default');
  });

  it('sorts Zapret strategies by test results (best to worst) and alphabetical', () => {
    const list = ['general (ALT10).bat', 'general (ALT2).bat', 'general.bat'];
    const summaries: Record<string, ZapretStrategySummary> = {
      'general (ALT2).bat': {
        strategy: 'general (ALT2).bat',
        passedChecks: 16,
        totalChecks: 16,
        httpOk: 4,
        httpErr: 0,
        httpUnsup: 0,
        pingOk: 4,
        pingFail: 0,
        avgPingMs: 42,
        successRate: 100,
        testedAt: '2026-12-06',
        best: true,
      },
      'general (ALT10).bat': {
        strategy: 'general (ALT10).bat',
        passedChecks: 10,
        totalChecks: 16,
        httpOk: 2,
        httpErr: 2,
        httpUnsup: 0,
        pingOk: 4,
        pingFail: 0,
        avgPingMs: 85,
        successRate: 62,
        testedAt: '2026-12-06',
      },
    };

    expect(sortZapretStrategiesByMode(list, 'default', summaries)).toEqual(list);
    expect(sortZapretStrategiesByMode(list, 'alpha', summaries)).toEqual([
      'general.bat',
      'general (ALT2).bat',
      'general (ALT10).bat',
    ]);
    expect(sortZapretStrategiesByMode(list, 'test', summaries)).toEqual([
      'general (ALT2).bat',
      'general (ALT10).bat',
      'general.bat',
    ]);
  });

  it('sorts ByeDPI strategies and SNIs by default, alphabetical, and test results', () => {
    const presets: ByeDPIStrategyPreset[] = [
      { id: 'win_default', name: 'Win Default', args: '--split 1', usesSni: false },
      { id: 'bbdpi_02', name: 'BBDPI #02', args: '-n {sni}', usesSni: true },
      { id: 'bbdpi_01', name: 'BBDPI #01', args: '-s1', usesSni: false },
    ];
    const summaries: Record<string, ZapretStrategySummary> = {
      bbdpi_01: {
        strategy: 'bbdpi_01',
        passedChecks: 16,
        totalChecks: 16,
        httpOk: 4,
        httpErr: 0,
        httpUnsup: 0,
        pingOk: 4,
        pingFail: 0,
        avgPingMs: 30,
        successRate: 100,
        testedAt: '2026-12-06',
        best: true,
      },
      win_default: {
        strategy: 'win_default',
        passedChecks: 14,
        totalChecks: 16,
        httpOk: 3,
        httpErr: 1,
        httpUnsup: 0,
        pingOk: 4,
        pingFail: 0,
        avgPingMs: 50,
        successRate: 87,
        testedAt: '2026-12-06',
      },
    };

    expect(sortByeDPIStrategiesByMode(presets, 'default', summaries).map(p => p.id)).toEqual([
      'win_default',
      'bbdpi_02',
      'bbdpi_01',
    ]);
    expect(sortByeDPIStrategiesByMode(presets, 'alpha', summaries).map(p => p.id)).toEqual([
      'bbdpi_01',
      'bbdpi_02',
      'win_default',
    ]);
    expect(sortByeDPIStrategiesByMode(presets, 'test', summaries).map(p => p.id)).toEqual([
      'bbdpi_01',
      'win_default',
      'bbdpi_02',
    ]);

    const snis = ['www.google.com', 'ya.ru', 'gosuslugi.ru'];
    const sniSummaries: Record<string, ByeDPISNITestResult> = {
      'gosuslugi.ru': {
        sni: 'gosuslugi.ru',
        passedChecks: 16,
        totalChecks: 16,
        avgPingMs: 25,
        successRate: 100,
        best: true,
      },
      'ya.ru': {
        sni: 'ya.ru',
        passedChecks: 12,
        totalChecks: 16,
        avgPingMs: 40,
        successRate: 75,
      },
    };

    expect(sortByeDPISnisByMode(snis, 'default', sniSummaries)).toEqual(snis);
    expect(sortByeDPISnisByMode(snis, 'alpha', sniSummaries)).toEqual([
      'gosuslugi.ru',
      'www.google.com',
      'ya.ru',
    ]);
    expect(sortByeDPISnisByMode(snis, 'test', sniSummaries)).toEqual([
      'gosuslugi.ru',
      'ya.ru',
      'www.google.com',
    ]);
  });
});
