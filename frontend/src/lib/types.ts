export const ZAPRET_SERVER_ID = '__zapret_default__';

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
  kind?: 'wdtt' | 'zapret';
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
  best?: boolean;
}

export interface ZapretStrategyTestReport {
  strategy: string;
  summary: ZapretStrategySummary;
  targets: ZapretTargetCheckResult[];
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
}

export type TunnelState = 'idle' | 'connecting' | 'connected' | 'disconnecting';

export const DEFAULT_SETTINGS: AppSettings = {
  autoStart: true,
  obfsMode: 'audio',
  obfsAccepted: false,
  turnTcp: false,
};