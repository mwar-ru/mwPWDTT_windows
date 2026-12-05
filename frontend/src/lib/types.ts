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

export interface ZapretInfo {
  resolvedDir: string;
  customDir: string;
  found: boolean;
  winwsPath: string;
  strategies: string[];
  selected: string;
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
  return `${bestStar}${base} — ✓ ${sum.passedChecks}/${sum.totalChecks}${pingPart}`;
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
  const sniPart = sum.testedSni ? ` · SNI:${sum.testedSni}` : '';
  return `${bestStar}${base} — ✓ ${sum.passedChecks}/${sum.totalChecks}${pingPart}${sniPart}`;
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
  byedpiDir?: string;
  byedpiStrategy?: string;
  byedpiSni?: string;
  byedpiSystemProxy?: boolean;
}

export type TunnelState = 'idle' | 'connecting' | 'connected' | 'disconnecting';

export const DEFAULT_SETTINGS: AppSettings = {
  autoStart: true,
  obfsMode: 'audio',
  obfsAccepted: false,
  turnTcp: false,
};