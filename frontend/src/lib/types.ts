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