export const ZAPRET_SERVER_ID = '__zapret_default__';
export const BYEDPI_SERVER_ID = '__byedpi_default__';

export interface Server {
  id: string;
  name: string;
  host: string;
  password: string;
  deviceId?: string;
  ping?: number;
  icon?: string;
  hashes?: [string, string, string, string];
  power?: number;
  kind?: 'wdtt' | 'zapret' | 'byedpi';
}

export type ListSortMode = 'default' | 'alpha' | 'test';

export const DEFAULT_SPEED_TEST_TOP_N = 5;
export const SPEED_TEST_TOP_N_PRESETS = [3, 5, 10] as const;

export function normalizeSpeedTestTopN(n?: number): number {
  if (typeof n !== 'number' || !Number.isFinite(n) || Math.floor(n) <= 0) {
    return DEFAULT_SPEED_TEST_TOP_N;
  }
  const intVal = Math.floor(n);
  if (intVal > 100) return 100;
  return intVal;
}

export interface ZapretInfo {
  resolvedDir: string;
  customDir: string;
  found: boolean;
  winwsPath: string;
  strategies: string[];
  selected: string;
  strategySort?: string;
  speedTestTopN?: number;
  installedVersion?: string;
  recommendedVersion?: string;
  latestVersion?: string;
  updateAvailable?: boolean;
  updateError?: string;
  releasesUrl?: string;
}

export interface ByeDPIStrategyPreset {
  id: string;
  name: string;
  args: string;
  usesSni: boolean;
  custom?: boolean;
  synced?: boolean;
}

export interface ByeDPISNITestResult {
  sni: string;
  passedChecks: number;
  totalChecks: number;
  avgPingMs: number;
  successRate: number;
  strategy?: string;
  testedAt?: string;
  best?: boolean;
}

export interface ByeDPISyncResult {
  addedStrategies: number;
  addedSnis?: string[];
  totalStrategies: number;
  totalSnis: number;
  info: ByeDPIInfo;
}

export interface ByeDPIInfo {
  resolvedDir: string;
  customDir: string;
  found: boolean;
  ciadpiPath: string;
  strategies: ByeDPIStrategyPreset[];
  selected: string;
  selectedName: string;
  selectedArgs: string;
  effectiveArgs: string;
  sni: string;
  sniPresets: string[];
  systemProxy: boolean;
  strategySort?: string;
  sniSort?: string;
  speedTestTopN?: number;
  sniTestSummaries?: Record<string, ByeDPISNITestResult>;
  installedVersion?: string;
  recommendedVersion?: string;
  latestVersion?: string;
  updateAvailable?: boolean;
  updateError?: string;
  releasesUrl?: string;
}

export interface ZapretTargetCheckResult {
  name: string;
  url?: string;
  pingTarget?: string;
  isUrl: boolean;
  httpStatus?: string; // OK | ERR | SSL | UNSUP
  tls12?: string;      // OK | ERR | SSL | UNSUP
  tls13?: string;      // OK | ERR | SSL | UNSUP
  pingMs: number;
  pingText: string;
  passed: number;
  total: number;
}

export interface ZapretStrategySummary {
  strategy: string;
  passedChecks: number;
  totalChecks: number;
  httpOk: number;
  httpErr: number;
  httpUnsup: number;
  pingOk: number;
  pingFail: number;
  avgPingMs: number;
  successRate: number;
  speedMbps?: number;
  testedAt: string;
  testedSni?: string;
  best?: boolean;
}

export interface ZapretStrategyTestReport {
  strategy: string;
  summary: ZapretStrategySummary;
  targets: ZapretTargetCheckResult[];
  testedSni?: string;
  sniResults?: ByeDPISNITestResult[];
  error?: string;
}

export interface ZapretTestProgress {
  running: boolean;
  currentStrategy: string;
  currentIndex: number;
  totalStrategies: number;
  phase: string;
  lastReport?: ZapretStrategyTestReport;
}

export function normalizeStrategyForSort(name: string): string {
  return name
    .trim()
    .toLowerCase()
    .replace(/\.bat$/i, '')
    .replace(/[()_\-\s]+/g, ' ')
    .trim();
}

export function compareNaturalStrings(a: string, b: string): number {
  let ia = 0;
  let ib = 0;
  while (ia < a.length && ib < b.length) {
    const ca = a.charCodeAt(ia);
    const cb = b.charCodeAt(ib);
    const da = ca >= 48 && ca <= 57;
    const db = cb >= 48 && cb <= 57;
    if (da && db) {
      let ja = ia;
      while (ja < a.length && a.charCodeAt(ja) >= 48 && a.charCodeAt(ja) <= 57) ja++;
      let jb = ib;
      while (jb < b.length && b.charCodeAt(jb) >= 48 && b.charCodeAt(jb) <= 57) jb++;
      const na = parseInt(a.slice(ia, ja), 10);
      const nb = parseInt(b.slice(ib, jb), 10);
      if (na !== nb) return na < nb ? -1 : 1;
      ia = ja;
      ib = jb;
      continue;
    }
    if (ca !== cb) return ca < cb ? -1 : 1;
    ia++;
    ib++;
  }
  if (a.length !== b.length) return a.length < b.length ? -1 : 1;
  return 0;
}

export function compareZapretStrategies(a: string, b: string): number {
  const na = normalizeStrategyForSort(a);
  const nb = normalizeStrategyForSort(b);
  const cmp = compareNaturalStrings(na, nb);
  if (cmp !== 0) return cmp;
  const la = a.trim().toLowerCase();
  const lb = b.trim().toLowerCase();
  return la < lb ? -1 : la > lb ? 1 : 0;
}

export function sortZapretStrategies(list: string[]): string[] {
  return [...list].sort(compareZapretStrategies);
}

export function hasAnyTestResults(
  summaries?: Record<string, { totalChecks?: number } | undefined>,
): boolean {
  if (!summaries) return false;
  return Object.values(summaries).some(s => (s?.totalChecks ?? 0) > 0);
}

export function resolveEffectiveSortMode(
  savedMode?: string,
  hasTests = false,
): ListSortMode {
  const norm = (savedMode || '').trim().toLowerCase();
  if (norm === 'default' || norm === 'alpha' || norm === 'test') {
    return norm;
  }
  return hasTests ? 'test' : 'default';
}

export function nextSortMode(current: ListSortMode): ListSortMode {
  if (current === 'default') return 'alpha';
  if (current === 'alpha') return 'test';
  return 'default';
}

export function formatSortModeLabel(mode: ListSortMode): string {
  if (mode === 'alpha') return 'По алфавиту (А–Я)';
  if (mode === 'test') return 'По результатам тестов';
  return 'По умолчанию';
}

function compareTestSummariesDesc(
  a?: { passedChecks?: number; totalChecks?: number; avgPingMs?: number; successRate?: number; speedMbps?: number; best?: boolean },
  b?: { passedChecks?: number; totalChecks?: number; avgPingMs?: number; successRate?: number; speedMbps?: number; best?: boolean },
): number {
  const aTested = Boolean(a && (a.totalChecks ?? 0) > 0);
  const bTested = Boolean(b && (b.totalChecks ?? 0) > 0);
  if (aTested !== bTested) return aTested ? -1 : 1;
  if (!aTested || !bTested || !a || !b) return 0;

  const aPassed = a.passedChecks ?? 0;
  const bPassed = b.passedChecks ?? 0;
  if (aPassed !== bPassed) return bPassed - aPassed;

  const aRate = a.successRate ?? 0;
  const bRate = b.successRate ?? 0;
  if (aRate !== bRate) return bRate - aRate;

  const aSpeed = a.speedMbps ?? 0;
  const bSpeed = b.speedMbps ?? 0;
  if (aSpeed > 0 && bSpeed > 0 && Math.abs(aSpeed - bSpeed) >= 0.5) {
    return bSpeed - aSpeed;
  }

  const aPing = a.avgPingMs ?? 0;
  const bPing = b.avgPingMs ?? 0;
  if (aPing > 0 && bPing > 0 && aPing !== bPing) return aPing - bPing;
  if ((aPing > 0) !== (bPing > 0)) return aPing > 0 ? -1 : 1;

  if (aSpeed !== bSpeed) return bSpeed - aSpeed;

  if (Boolean(a.best) !== Boolean(b.best)) return a.best ? -1 : 1;
  return 0;
}

export function sortZapretStrategiesByMode(
  list: string[],
  mode: ListSortMode,
  summaries?: Record<string, ZapretStrategySummary>,
): string[] {
  const copy = [...list];
  if (mode === 'alpha') {
    return copy.sort(compareZapretStrategies);
  }
  if (mode === 'test') {
    const indexMap = new Map<string, number>();
    copy.forEach((item, idx) => indexMap.set(item, idx));
    return copy.sort((a, b) => {
      const cmp = compareTestSummariesDesc(summaries?.[a], summaries?.[b]);
      if (cmp !== 0) return cmp;
      return (indexMap.get(a) ?? 0) - (indexMap.get(b) ?? 0);
    });
  }
  return copy;
}

export function sortByeDPIStrategiesByMode(
  list: ByeDPIStrategyPreset[],
  mode: ListSortMode,
  summaries?: Record<string, ZapretStrategySummary>,
): ByeDPIStrategyPreset[] {
  const copy = [...list];
  if (mode === 'alpha') {
    return copy.sort((a, b) => {
      const cmp = compareNaturalStrings(
        normalizeStrategyForSort(a.name),
        normalizeStrategyForSort(b.name),
      );
      if (cmp !== 0) return cmp;
      return compareNaturalStrings(a.id.toLowerCase(), b.id.toLowerCase());
    });
  }
  if (mode === 'test') {
    const indexMap = new Map<string, number>();
    copy.forEach((item, idx) => indexMap.set(item.id, idx));
    return copy.sort((a, b) => {
      const cmp = compareTestSummariesDesc(summaries?.[a.id], summaries?.[b.id]);
      if (cmp !== 0) return cmp;
      return (indexMap.get(a.id) ?? 0) - (indexMap.get(b.id) ?? 0);
    });
  }
  return copy;
}

export function getByeDPISniSummary(
  sni: string,
  sniSummaries?: Record<string, ByeDPISNITestResult>,
): ByeDPISNITestResult | undefined {
  if (!sniSummaries || !sni) return undefined;
  const trimmed = sni.trim();
  return sniSummaries[trimmed] ?? sniSummaries[trimmed.toLowerCase()];
}

export function sortByeDPISnisByMode(
  list: string[],
  mode: ListSortMode,
  sniSummaries?: Record<string, ByeDPISNITestResult>,
): string[] {
  const copy = [...list];
  if (mode === 'alpha') {
    return copy.sort((a, b) =>
      compareNaturalStrings(a.trim().toLowerCase(), b.trim().toLowerCase()),
    );
  }
  if (mode === 'test') {
    const indexMap = new Map<string, number>();
    copy.forEach((item, idx) => indexMap.set(item, idx));
    return copy.sort((a, b) => {
      const sumA = getByeDPISniSummary(a, sniSummaries);
      const sumB = getByeDPISniSummary(b, sniSummaries);
      const cmp = compareTestSummariesDesc(sumA, sumB);
      if (cmp !== 0) return cmp;
      return (indexMap.get(a) ?? 0) - (indexMap.get(b) ?? 0);
    });
  }
  return copy;
}

export function formatZapretStrategyLabel(
  strategy: string,
  summaries?: Record<string, ZapretStrategySummary>,
  stripBat = false,
): string {
  const base = stripBat ? strategy.replace(/\.bat$/i, '') : strategy;
  if (!summaries) return base;
  const sum = summaries[strategy];
  if (!sum || sum.totalChecks <= 0) return base;
  const bestStar = sum.best ? '★ ' : '';
  const pingPart = sum.avgPingMs > 0 ? ` · ${sum.avgPingMs} мс` : '';
  const speedPart = (sum.speedMbps ?? 0) > 0 ? ` · ↓ ${sum.speedMbps!.toFixed(1)} Мбит/с` : '';
  return `${bestStar}${base} — ✓ ${sum.passedChecks}/${sum.totalChecks}${pingPart}${speedPart}`;
}

export function formatByeDPIStrategyLabel(
  preset: ByeDPIStrategyPreset,
  summaries?: Record<string, ZapretStrategySummary>,
): string {
  const sniTag = preset.usesSni ? ' [SNI]' : '';
  const prefix = preset.custom ? '✎ ' : preset.synced ? '↻ ' : '';
  const base = `${prefix}${preset.name}${sniTag}`;
  if (!summaries) return base;
  const sum = summaries[preset.id];
  if (!sum || sum.totalChecks <= 0) return base;
  const bestStar = sum.best ? '★ ' : '';
  const pingPart = sum.avgPingMs > 0 ? ` · ${sum.avgPingMs} мс` : '';
  const speedPart = (sum.speedMbps ?? 0) > 0 ? ` · ↓ ${sum.speedMbps!.toFixed(1)} Мбит/с` : '';
  const sniPart = sum.testedSni ? ` · SNI:${sum.testedSni}` : '';
  return `${bestStar}${base} — ✓ ${sum.passedChecks}/${sum.totalChecks}${pingPart}${speedPart}${sniPart}`;
}

export interface AppSettings {
  autoStart: boolean;
  obfsMode: 'audio' | 'video';
  obfsAccepted: boolean;
  turnTcp: boolean;
  proxyMode?: boolean;
  proxyPort?: number;
  autoConnect?: boolean;
  startMinimized?: boolean;
  zapretDir?: string;
  zapretStrategy?: string;
  zapretStrategySort?: ListSortMode;
  zapretSpeedTestTopN?: number;
  byedpiDir?: string;
  byedpiStrategy?: string;
  byedpiSni?: string;
  byedpiSystemProxy?: boolean;
  byedpiStrategySort?: ListSortMode;
  byedpiSniSort?: ListSortMode;
  byedpiSpeedTestTopN?: number;
}

export type TunnelState = 'idle' | 'connecting' | 'connected' | 'disconnecting';

export const DEFAULT_SETTINGS: AppSettings = {
  autoStart: true,
  obfsMode: 'audio',
  obfsAccepted: false,
  turnTcp: false,
};