import { useState, useEffect, useCallback } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  IconSettings2,
  IconRocket,
  IconNetwork,
  IconRefresh,
  IconCopy,
  IconCheck,
  IconFileText,
  IconPalette,
  IconSun,
  IconMoon,
  IconDeviceDesktop,
  IconBolt,
  IconShield,
  IconFolder,
  IconExternalLink,
  IconPlayerPlay,
  IconPlayerStop,
  IconTrophy,
  IconChevronLeft,
  IconChevronRight,
  IconPlus,
  IconTrash,
  IconPencil,
  IconX,
  IconCloudDownload,
  IconArrowsSort,
} from '@tabler/icons-react';
import appIcon from '../assets/app-icon.png';
import { settingsStore } from '../lib/store';
import type {
  AppSettings,
  ByeDPIInfo,
  ByeDPISNITestResult,
  ByeDPIStrategyPreset,
  ByeDPISyncResult,
  ZapretInfo,
  ZapretStrategySummary,
  ZapretStrategyTestReport,
  ZapretTestProgress,
} from '../lib/types';
import {
  SPEED_TEST_TOP_N_PRESETS,
  formatByeDPIStrategyLabel,
  formatSortModeLabel,
  formatZapretStrategyLabel,
  getByeDPISniSummary,
  hasAnyTestResults,
  nextSortMode,
  normalizeSpeedTestTopN,
  resolveEffectiveSortMode,
  sortByeDPISnisByMode,
  sortByeDPIStrategiesByMode,
  sortZapretStrategies,
  sortZapretStrategiesByMode,
} from '../lib/types';
import { CheckUpdate, GetVersion } from '../../wailsjs/go/backend/App';
import { EventsOn, BrowserOpenURL } from '../../wailsjs/runtime/runtime';
import { toastStore } from '../lib/stores/toastStore';
import { tunnelStore } from '../lib/stores/tunnelStore';
import { themeStore } from '../lib/stores/themeStore';
import type { Theme } from '../lib/stores/themeStore';
import { splitTunnelApi } from '../lib/splitTunnelApi';
import {
  enterProxyMode,
  leaveProxyMode,
  requestProxyReconnect,
  syncProxyStandbyBackend,
} from '../lib/utils/proxyModeGuard';
import { getUpdatePauseState, setPauseNextUpdate } from '../lib/utils/updateSkip';
import './ForkSettings.css';

const ZAPRET_RELEASES_URL = 'https://github.com/Flowseal/zapret-discord-youtube/releases';
const BYEDPI_RELEASES_URL = 'https://github.com/hufrea/byedpi/releases';

type SettingsTab = 'general' | 'zapret' | 'byedpi';

const FALLBACK_SNI_PRESETS = [
  'www.google.com',
  'ya.ru',
  'vk.com',
  'gosuslugi.ru',
  'sberbank.ru',
  'ozon.ru',
  'rutube.ru',
  'mail.ru',
  'cloudflare.com',
  '???.google.com',
];

const FALLBACK_BYEDPI_PRESETS: ByeDPIStrategyPreset[] = [
  {
    id: 'win_default',
    name: 'Win Default (byedpi.bat) · Split + Disorder + TLSRec',
    args: '--split 1 --disorder 3+s --mod-http=h,d --auto=torst --tlsrec 1+s',
    usesSni: false,
  },
  {
    id: 'bbdpi_01',
    name: 'BBDPI #01 · Fake -200 + Split/Disorder Auto',
    args: '-s3:5:2+sm -f-200 -Qr -a1 -At,r,s -d1 -s4+sm -s8+sm -d10:3:4+sm -a1 -At,r,s -o2 -f-30 -At,r,s -Mh -r6+s -s2:7:2+sm -s16:6:3+sm -f-250 -a1 -At,r,s -s3+sm -s6+sm -s7+sm -q30+sm -a1',
    usesSni: false,
  },
  {
    id: 'bbdpi_05',
    name: 'BBDPI #05 · Fake SNI ({sni}) + Fake -204 Auto',
    args: '-n {sni} -Qr -s1+sm -f-204 -a1 -At,r,s -d1 -s3+s -s5+s -a1 -At,r,s -o2 -f-43 -a1 -At,r,s -r6 -Mh -s1+s -s3+sm -a1',
    usesSni: true,
  },
];

type WailsAppExt = {
  GetStartMinimized?: () => Promise<boolean>;
  SetStartMinimized?: (v: boolean) => Promise<void>;
  OpenUpdateLog?: () => Promise<void>;
  GetZapretInfo?: () => Promise<ZapretInfo>;
  CheckZapretUpdate?: () => Promise<ZapretInfo>;
  UpdateZapret?: () => Promise<ZapretInfo>;
  InstallZapretVersion?: (targetVersion: string) => Promise<ZapretInfo>;
  OpenZapretReleasesPage?: () => Promise<void>;
  GetZapretTestSummaries?: () => Promise<Record<string, ZapretStrategySummary>>;
  GetZapretTestReports?: () => Promise<Record<string, ZapretStrategyTestReport>>;
  TestZapretStrategy?: (strategy: string) => Promise<ZapretStrategyTestReport>;
  TestAllZapretStrategies?: () => Promise<ZapretStrategyTestReport[]>;
  StopZapretTests?: () => Promise<void>;
  SetZapretConfig?: (customDir: string, strategy: string) => Promise<ZapretInfo>;
  SetZapretStrategySort?: (sortMode: string) => Promise<ZapretInfo>;
  SetZapretSpeedTestTopN?: (topN: number) => Promise<ZapretInfo>;
  PickZapretDirDialog?: () => Promise<string>;
  // ByeDPI bindings
  GetByeDPIInfo?: () => Promise<ByeDPIInfo>;
  CheckByeDPIUpdate?: () => Promise<ByeDPIInfo>;
  UpdateByeDPI?: () => Promise<ByeDPIInfo>;
  InstallByeDPIVersion?: (targetVersion: string) => Promise<ByeDPIInfo>;
  OpenByeDPIReleasesPage?: () => Promise<void>;
  SetByeDPIConfig?: (customDir: string, strategy: string, sni: string, systemProxy: boolean) => Promise<ByeDPIInfo>;
  SetByeDPIStrategySort?: (sortMode: string) => Promise<ByeDPIInfo>;
  SetByeDPISNISort?: (sortMode: string) => Promise<ByeDPIInfo>;
  SetByeDPISpeedTestTopN?: (topN: number) => Promise<ByeDPIInfo>;
  SaveByeDPICustomStrategy?: (id: string, name: string, args: string) => Promise<ByeDPIInfo>;
  DeleteByeDPICustomStrategy?: (id: string) => Promise<ByeDPIInfo>;
  AddByeDPISNI?: (sni: string) => Promise<ByeDPIInfo>;
  DeleteByeDPISNI?: (sni: string) => Promise<ByeDPIInfo>;
  SyncByeDPIWithByeByeDPI?: () => Promise<ByeDPISyncResult>;
  PickByeDPIDirDialog?: () => Promise<string>;
  GetByeDPITestSummaries?: () => Promise<Record<string, ZapretStrategySummary>>;
  GetByeDPISNITestSummaries?: () => Promise<Record<string, ByeDPISNITestResult>>;
  GetByeDPITestReports?: () => Promise<Record<string, ZapretStrategyTestReport>>;
  TestByeDPIStrategy?: (strategyId: string) => Promise<ZapretStrategyTestReport>;
  TestByeDPIStrategyWithSNIs?: (strategyId: string, snis: string[], forceSni: boolean) => Promise<ZapretStrategyTestReport>;
  TestAllByeDPIStrategies?: () => Promise<ZapretStrategyTestReport[]>;
  TestAllByeDPIStrategiesWithSNIs?: (snis: string[]) => Promise<ZapretStrategyTestReport[]>;
  StopByeDPITests?: () => Promise<void>;
};

function getAppExt(): WailsAppExt | undefined {
  return (window as unknown as { go?: { backend?: { App?: WailsAppExt } } })?.go?.backend?.App;
}

function tokenBadgeStyle(status?: string): { color: string; bg: string; border: string } {
  const s = (status || '').toUpperCase();
  if (s === 'OK') {
    return {
      color: '#10b981',
      bg: 'rgba(16, 185, 129, 0.14)',
      border: 'rgba(16, 185, 129, 0.35)',
    };
  }
  if (s === 'UNSUP') {
    return {
      color: '#f59e0b',
      bg: 'rgba(245, 158, 11, 0.14)',
      border: 'rgba(245, 158, 11, 0.35)',
    };
  }
  return {
    color: '#ef4444',
    bg: 'rgba(239, 68, 68, 0.14)',
    border: 'rgba(239, 68, 68, 0.35)',
  };
}

export default function ForkSettings() {
  const [searchParams, setSearchParams] = useSearchParams();
  const initialTab = ((): SettingsTab => {
    const q = searchParams.get('tab');
    if (q === 'zapret' || q === 'byedpi' || q === 'general') return q;
    return 'general';
  })();
  const [activeTab, setActiveTab] = useState<SettingsTab>(initialTab);

  useEffect(() => {
    const q = searchParams.get('tab');
    if (q === 'zapret' || q === 'byedpi' || q === 'general') {
      setActiveTab(q);
    }
  }, [searchParams]);

  const handleSwitchTab = (tab: SettingsTab) => {
    setActiveTab(tab);
    setSearchParams({ tab }, { replace: true });
  };

  const [settings, setSettings] = useState<AppSettings>(() => settingsStore.get());
  const [version, setVersion] = useState('...');
  const [theme, setTheme] = useState<Theme>(() => themeStore.get());
  const [updatePause, setUpdatePause] = useState(() => getUpdatePauseState());
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [copiedMihomo, setCopiedMihomo] = useState(false);

  // Zapret state
  const [zapretInfo, setZapretInfo] = useState<ZapretInfo | null>(null);
  const [checkingZapretVer, setCheckingZapretVer] = useState(false);
  const [updatingZapret, setUpdatingZapret] = useState(false);
  const [testSummaries, setTestSummaries] = useState<Record<string, ZapretStrategySummary>>({});
  const [testReports, setTestReports] = useState<Record<string, ZapretStrategyTestReport>>({});
  const [testingZapret, setTestingZapret] = useState(false);
  const [testProgress, setTestProgress] = useState<ZapretTestProgress | null>(null);
  const [activeReport, setActiveReport] = useState<ZapretStrategyTestReport | null>(null);
  const [zapretCustomTopNOpen, setZapretCustomTopNOpen] = useState(false);
  const [zapretCustomTopNInput, setZapretCustomTopNInput] = useState('');

  // ByeDPI state
  const [byedpiInfo, setByeDPIInfo] = useState<ByeDPIInfo | null>(null);
  const [checkingByeDPIVer, setCheckingByeDPIVer] = useState(false);
  const [updatingByeDPI, setUpdatingByeDPI] = useState(false);
  const [syncingByeByeDPI, setSyncingByeByeDPI] = useState(false);
  const [lastByeDPISyncNote, setLastByeDPISyncNote] = useState<string>('');
  const [sniInput, setSniInput] = useState<string>('');
  const [byedpiTestMultiSni, setByeDPITestMultiSni] = useState<boolean>(true);
  const [byedpiTestSnis, setByeDPITestSnis] = useState<string[]>(FALLBACK_SNI_PRESETS);
  const [customEditorOpen, setCustomEditorOpen] = useState(false);
  const [editingCustomId, setEditingCustomId] = useState<string>('');
  const [customNameInput, setCustomNameInput] = useState<string>('');
  const [customArgsInput, setCustomArgsInput] = useState<string>('');
  const [byedpiSummaries, setByeDPISummaries] = useState<Record<string, ZapretStrategySummary>>({});
  const [byedpiSniSummaries, setByeDPISniSummaries] = useState<Record<string, ByeDPISNITestResult>>({});
  const [byedpiReports, setByeDPIReports] = useState<Record<string, ZapretStrategyTestReport>>({});
  const [testingByeDPI, setTestingByeDPI] = useState(false);
  const [byedpiProgress, setByeDPIProgress] = useState<ZapretTestProgress | null>(null);
  const [activeByeDPIReport, setActiveByeDPIReport] = useState<ZapretStrategyTestReport | null>(null);
  const [byedpiCustomTopNOpen, setByeDPICustomTopNOpen] = useState(false);
  const [byedpiCustomTopNInput, setByeDPICustomTopNInput] = useState('');

  const proxyEnabled = !!settings.proxyMode;
  const proxyPort = settings.proxyPort || 10808;
  const isUpdatePaused = updatePause.pausedNext || Boolean(updatePause.skippedVersion);

  const update = useCallback(<K extends keyof AppSettings>(key: K, value: AppSettings[K]) => {
    setSettings(s => {
      if (s[key] === value) return s;
      const next = { ...s, [key]: value };
      settingsStore.save(next);
      return next;
    });
  }, []);

  const refreshTestSummaries = useCallback(async () => {
    try {
      const ext = getAppExt();
      if (ext?.GetZapretTestSummaries) {
        const map = await ext.GetZapretTestSummaries();
        if (map) {
          setTestSummaries(map);
          window.dispatchEvent(new Event('mwpwdtt:zapret-summaries-updated'));
        }
      }
      if (ext?.GetZapretTestReports) {
        const repMap = await ext.GetZapretTestReports();
        if (repMap && Object.keys(repMap).length > 0) {
          setTestReports(repMap);
          setActiveReport(prev => {
            if (prev && repMap[prev.strategy]) return repMap[prev.strategy];
            const cur = settingsStore.get().zapretStrategy;
            if (cur && repMap[cur]) return repMap[cur];
            const sortedKeys = sortZapretStrategies(Object.keys(repMap));
            const bestKey = sortedKeys.find(k => repMap[k]?.summary?.best) || sortedKeys[0];
            return bestKey ? repMap[bestKey] : prev;
          });
        }
      }
    } catch {
      // ignore
    }
  }, []);

  const refreshByeDPISummaries = useCallback(async () => {
    try {
      const ext = getAppExt();
      if (ext?.GetByeDPITestSummaries) {
        const map = await ext.GetByeDPITestSummaries();
        if (map) {
          setByeDPISummaries(map);
          window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
        }
      }
      if (ext?.GetByeDPISNITestSummaries) {
        const sniMap = await ext.GetByeDPISNITestSummaries();
        if (sniMap) {
          setByeDPISniSummaries(sniMap);
        }
      }
      if (ext?.GetByeDPITestReports) {
        const repMap = await ext.GetByeDPITestReports();
        if (repMap && Object.keys(repMap).length > 0) {
          setByeDPIReports(repMap);
          setActiveByeDPIReport(prev => {
            if (prev && repMap[prev.strategy]) return repMap[prev.strategy];
            const cur = settingsStore.get().byedpiStrategy;
            if (cur && repMap[cur]) return repMap[cur];
            const sortedKeys = sortZapretStrategies(Object.keys(repMap));
            const bestKey = sortedKeys.find(k => repMap[k]?.summary?.best) || sortedKeys[0];
            return bestKey ? repMap[bestKey] : prev;
          });
        }
      }
    } catch {
      // ignore
    }
  }, []);

  const refreshZapret = useCallback(async (checkRemote = true) => {
    try {
      const ext = getAppExt();
      if (ext?.GetZapretInfo) {
        const localInfo = await ext.GetZapretInfo();
        setZapretInfo(prev => ({
          ...localInfo,
          latestVersion: prev?.latestVersion || localInfo.latestVersion,
          updateAvailable: prev?.updateAvailable ?? localInfo.updateAvailable,
        }));
        if (localInfo.strategySort) {
          update('zapretStrategySort', localInfo.strategySort as AppSettings['zapretStrategySort']);
        }
        if (localInfo.speedTestTopN) {
          update('zapretSpeedTestTopN', normalizeSpeedTestTopN(localInfo.speedTestTopN));
        }
      }
      void refreshTestSummaries();
      if (checkRemote && ext?.CheckZapretUpdate) {
        setCheckingZapretVer(true);
        try {
          const remoteInfo = await ext.CheckZapretUpdate();
          setZapretInfo(remoteInfo);
        } finally {
          setCheckingZapretVer(false);
        }
      }
    } catch {
      // ignore
    }
  }, [refreshTestSummaries, update]);

  const refreshByeDPI = useCallback(async (checkRemote = true) => {
    try {
      const ext = getAppExt();
      if (ext?.GetByeDPIInfo) {
        const localInfo = await ext.GetByeDPIInfo();
        setByeDPIInfo(prev => ({
          ...localInfo,
          latestVersion: prev?.latestVersion || localInfo.latestVersion,
          updateAvailable: prev?.updateAvailable ?? localInfo.updateAvailable,
        }));
        if (localInfo.selected) {
          update('byedpiStrategy', localInfo.selected);
        }
        if (localInfo.sni) {
          update('byedpiSni', localInfo.sni);
        }
        if (localInfo.customDir !== undefined) {
          update('byedpiDir', localInfo.customDir);
        }
        if (localInfo.strategySort) {
          update('byedpiStrategySort', localInfo.strategySort as AppSettings['byedpiStrategySort']);
        }
        if (localInfo.sniSort) {
          update('byedpiSniSort', localInfo.sniSort as AppSettings['byedpiSniSort']);
        }
        if (localInfo.speedTestTopN) {
          update('byedpiSpeedTestTopN', normalizeSpeedTestTopN(localInfo.speedTestTopN));
        }
        if (localInfo.sniTestSummaries) {
          setByeDPISniSummaries(localInfo.sniTestSummaries);
        }
        if (localInfo.sniPresets && localInfo.sniPresets.length > 0) {
          setByeDPITestSnis(prev => {
            const valid = prev.filter(x => localInfo.sniPresets.includes(x));
            return valid.length > 0 ? valid : localInfo.sniPresets;
          });
        }
      }
      void refreshByeDPISummaries();
      if (checkRemote && ext?.CheckByeDPIUpdate) {
        setCheckingByeDPIVer(true);
        try {
          const remoteInfo = await ext.CheckByeDPIUpdate();
          setByeDPIInfo(remoteInfo);
          if (remoteInfo.sniTestSummaries) {
            setByeDPISniSummaries(remoteInfo.sniTestSummaries);
          }
        } finally {
          setCheckingByeDPIVer(false);
        }
      }
    } catch {
      // ignore
    }
  }, [refreshByeDPISummaries, update]);

  useEffect(() => {
    const unsubSettings = settingsStore.subscribe(s => setSettings(s));
    const unsubTheme = themeStore.subscribe(t => setTheme(t));
    const onPauseChanged = () => setUpdatePause(getUpdatePauseState());
    window.addEventListener('mwpwdtt:update-pause-changed', onPauseChanged);

    GetVersion().then(setVersion).catch(() => {});
    void refreshZapret(true);
    void refreshByeDPI(true);

    let offZapretProgress: (() => void) | undefined;
    let offByeDPIProgress: (() => void) | undefined;
    try {
      offZapretProgress = EventsOn('zapret_test_progress', (prog: ZapretTestProgress) => {
        setTestProgress(prog);
        setTestingZapret(Boolean(prog?.running));
        if (prog?.lastReport) {
          const rep = prog.lastReport;
          setTestReports(prev => ({ ...prev, [rep.strategy]: rep }));
          setActiveReport(rep);
          void refreshTestSummaries();
        }
      });
      offByeDPIProgress = EventsOn('byedpi_test_progress', (prog: ZapretTestProgress) => {
        setByeDPIProgress(prog);
        setTestingByeDPI(Boolean(prog?.running));
        if (prog?.lastReport) {
          const rep = prog.lastReport;
          setByeDPIReports(prev => ({ ...prev, [rep.strategy]: rep }));
          setActiveByeDPIReport(rep);
          void refreshByeDPISummaries();
        }
      });
    } catch {
      // outside Wails runtime
    }

    const ext = getAppExt();
    if (ext?.GetStartMinimized) {
      ext.GetStartMinimized().then(v => {
        if (v !== !!settingsStore.get().startMinimized) {
          update('startMinimized', v);
        }
      }).catch(() => {});
    }
    return () => {
      unsubSettings();
      unsubTheme();
      if (offZapretProgress) offZapretProgress();
      if (offByeDPIProgress) offByeDPIProgress();
      window.removeEventListener('mwpwdtt:update-pause-changed', onPauseChanged);
    };
  }, [update, refreshZapret, refreshByeDPI, refreshTestSummaries, refreshByeDPISummaries]);

  // ═══════════════════════════════════════════════════
  // ZAPRET HANDLERS
  // ═══════════════════════════════════════════════════

  const handleOpenZapretReleases = async () => {
    const url = zapretInfo?.releasesUrl || ZAPRET_RELEASES_URL;
    try {
      const ext = getAppExt();
      if (ext?.OpenZapretReleasesPage) {
        await ext.OpenZapretReleasesPage();
        return;
      }
      BrowserOpenURL(url);
    } catch {
      window.open(url, '_blank', 'noopener,noreferrer');
    }
  };

  const handlePickZapretDir = async () => {
    try {
      const ext = getAppExt();
      if (!ext?.PickZapretDirDialog || !ext?.SetZapretConfig) {
        toastStore.show('Доступно только в Windows-сборке', 3000);
        return;
      }
      const picked = await ext.PickZapretDirDialog();
      if (!picked) return;
      const info = await ext.SetZapretConfig(picked, settings.zapretStrategy || '');
      setZapretInfo(info);
      update('zapretDir', picked);
      if (info.selected) update('zapretStrategy', info.selected);
      void refreshZapret(true);
      toastStore.show(
        info.found
          ? `Папка Zapret подключена (найдено стратегий: ${info.strategies.length})`
          : 'Папка выбрана, но bin\\winws2.exe (или winws.exe) и .bat стратегии не найдены',
        3500,
      );
    } catch (e) {
      toastStore.show(`Ошибка выбора папки Zapret: ${String(e)}`, 4000);
    }
  };

  const handleResetZapretDir = async () => {
    try {
      update('zapretDir', '');
      const ext = getAppExt();
      if (ext?.SetZapretConfig) {
        const info = await ext.SetZapretConfig('', settings.zapretStrategy || '');
        setZapretInfo(info);
      }
      void refreshZapret(true);
      toastStore.show('Используется папка Zapret по умолчанию (рядом с программой)', 3000);
    } catch {
      // ignore
    }
  };

  const handleSelectZapretStrategy = async (strat: string) => {
    update('zapretStrategy', strat);
    try {
      const ext = getAppExt();
      if (ext?.SetZapretConfig) {
        const info = await ext.SetZapretConfig(settings.zapretDir || '', strat);
        setZapretInfo(prev => ({
          ...info,
          latestVersion: prev?.latestVersion || info.latestVersion,
          updateAvailable: prev?.updateAvailable ?? info.updateAvailable,
        }));
      }
      toastStore.show(`Стратегия Zapret применена: ${strat.replace(/\.bat$/i, '')}`, 2500);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка применения стратегии Zapret: ${msg}`, 4500);
    }
  };

  const handleCheckZapretVersion = async () => {
    if (checkingZapretVer || updatingZapret) return;
    const ext = getAppExt();
    if (!ext?.CheckZapretUpdate) {
      toastStore.show('Доступно только в Windows-сборке', 3000);
      return;
    }
    setCheckingZapretVer(true);
    try {
      const info = await ext.CheckZapretUpdate();
      setZapretInfo(info);
      if (info.updateError) {
        toastStore.show(`Ошибка проверки версии Zapret: ${info.updateError}`, 3500);
      } else if (info.updateAvailable && info.latestVersion) {
        toastStore.show(`Доступна новая версия Zapret: ${info.latestVersion}`, 3000);
      } else {
        toastStore.show(
          `Установлена актуальная версия Zapret (${info.installedVersion || info.latestVersion})`,
          3000,
        );
      }
    } catch (e) {
      toastStore.show(`Ошибка проверки Zapret: ${String(e)}`, 3500);
    } finally {
      setCheckingZapretVer(false);
    }
  };

  const handleUpdateZapret = async () => {
    if (updatingZapret) return;
    const ext = getAppExt();
    if (!ext?.UpdateZapret) {
      toastStore.show('Доступно только в Windows-сборке', 3000);
      return;
    }
    setUpdatingZapret(true);
    toastStore.show('Скачивание и установка обновления Zapret...', 3500);
    try {
      const updated = await ext.UpdateZapret();
      setZapretInfo(updated);
      if (updated.selected) {
        update('zapretStrategy', updated.selected);
      }
      toastStore.show(
        `Zapret успешно обновлён до версии ${updated.installedVersion || updated.latestVersion} (записано в zapret.version)`,
        3500,
      );
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка обновления Zapret: ${msg}`, 4500);
    } finally {
      setUpdatingZapret(false);
    }
  };

  const handleInstallRecommendedZapret = async () => {
    if (updatingZapret) return;
    const ext = getAppExt();
    const recVer = zapretInfo?.recommendedVersion || '2.0.0';
    if (!ext?.InstallZapretVersion && !ext?.UpdateZapret) {
      toastStore.show('Доступно только в Windows-сборке', 3000);
      return;
    }
    setUpdatingZapret(true);
    toastStore.show(`Скачивание и установка рекомендуемой версии Zapret v${recVer}...`, 3500);
    try {
      const updated = ext.InstallZapretVersion
        ? await ext.InstallZapretVersion(recVer)
        : await ext.UpdateZapret!();
      setZapretInfo(updated);
      if (updated.selected) {
        update('zapretStrategy', updated.selected);
      }
      toastStore.show(
        `Установлена рекомендуемая версия Zapret v${updated.installedVersion || recVer} (записано в zapret.version)`,
        3500,
      );
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка установки Zapret v${recVer}: ${msg}`, 4500);
    } finally {
      setUpdatingZapret(false);
    }
  };

  const handleTestCurrentStrategy = async () => {
    if (testingZapret || updatingZapret) return;
    const ext = getAppExt();
    if (!ext?.TestZapretStrategy) {
      toastStore.show('Тестирование стратегий доступно в Windows-сборке', 3000);
      return;
    }
    const strat = settings.zapretStrategy || zapretInfo?.selected || 'general (ALT).bat';
    setTestingZapret(true);
    try {
      const rep = await ext.TestZapretStrategy(strat);
      setTestReports(prev => ({ ...prev, [rep.strategy]: rep }));
      setActiveReport(rep);
      await refreshTestSummaries();
      const speedNote = (rep.summary.speedMbps ?? 0) > 0 ? ` · ↓ ${rep.summary.speedMbps!.toFixed(1)} Мбит/с` : '';
      toastStore.show(
        `Тест ${strat.replace(/\.bat$/i, '')}: успешно ${rep.summary.passedChecks}/${rep.summary.totalChecks} · ср. пинг ${rep.summary.avgPingMs} мс${speedNote}`,
        4000,
      );
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка теста стратегии: ${msg}`, 4000);
    } finally {
      setTestingZapret(false);
    }
  };

  const handleTestAllStrategies = async () => {
    if (testingZapret || updatingZapret) return;
    const ext = getAppExt();
    if (!ext?.TestAllZapretStrategies) {
      toastStore.show('Тестирование стратегий доступно в Windows-сборке', 3000);
      return;
    }
    setTestingZapret(true);
    toastStore.show('Запущено тестирование всех стратегий Zapret...', 3500);
    try {
      const reps = await ext.TestAllZapretStrategies();
      if (reps && reps.length > 0) {
        setTestReports(prev => {
          const next = { ...prev };
          for (const r of reps) next[r.strategy] = r;
          return next;
        });
      }
      await refreshTestSummaries();
      if (reps && reps.length > 0) {
        const best = reps.find(r => r.summary.best) || reps[0];
        setActiveReport(best);
        const speedNote = (best.summary.speedMbps ?? 0) > 0 ? `, ↓ ${best.summary.speedMbps!.toFixed(1)} Мбит/с` : '';
        toastStore.show(
          `Тестирование завершено. Лучшая стратегия: ${best.strategy.replace(/\.bat$/i, '')} (${best.summary.passedChecks}/${best.summary.totalChecks}, ${best.summary.avgPingMs} мс${speedNote})`,
          4500,
        );
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка тестирования: ${msg}`, 4000);
    } finally {
      setTestingZapret(false);
    }
  };

  const handleStopTests = async () => {
    try {
      await getAppExt()?.StopZapretTests?.();
      toastStore.show('Остановка тестирования...', 2500);
    } catch {
      // ignore
    }
  };

  // ═══════════════════════════════════════════════════
  // BYEDPI HANDLERS
  // ═══════════════════════════════════════════════════

  const handleOpenByeDPIReleases = async () => {
    const url = byedpiInfo?.releasesUrl || BYEDPI_RELEASES_URL;
    try {
      const ext = getAppExt();
      if (ext?.OpenByeDPIReleasesPage) {
        await ext.OpenByeDPIReleasesPage();
        return;
      }
      BrowserOpenURL(url);
    } catch {
      window.open(url, '_blank', 'noopener,noreferrer');
    }
  };

  const saveByeDPIConfig = async (
    nextDir: string,
    nextStrategy: string,
    nextSni: string,
    nextSysProxy: boolean,
  ): Promise<boolean> => {
    update('byedpiDir', nextDir);
    update('byedpiStrategy', nextStrategy);
    update('byedpiSni', nextSni);
    update('byedpiSystemProxy', nextSysProxy);
    try {
      const ext = getAppExt();
      if (ext?.SetByeDPIConfig) {
        const info = await ext.SetByeDPIConfig(nextDir, nextStrategy, nextSni, nextSysProxy);
        setByeDPIInfo(prev => ({
          ...info,
          latestVersion: prev?.latestVersion || info.latestVersion,
          updateAvailable: prev?.updateAvailable ?? info.updateAvailable,
        }));
      }
      window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
      return true;
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка применения настроек ByeDPI: ${msg}`, 4500);
      return false;
    }
  };

  const handlePickByeDPIDir = async () => {
    try {
      const ext = getAppExt();
      if (!ext?.PickByeDPIDirDialog) {
        toastStore.show('Доступно только в Windows-сборке', 3000);
        return;
      }
      const picked = await ext.PickByeDPIDirDialog();
      if (!picked) return;
      await saveByeDPIConfig(
        picked,
        settings.byedpiStrategy || byedpiInfo?.selected || 'win_default',
        settings.byedpiSni || byedpiInfo?.sni || 'www.google.com',
        settings.byedpiSystemProxy !== false,
      );
      void refreshByeDPI(true);
      toastStore.show(`Папка ByeDPI выбрана: ${picked}`, 3000);
    } catch (e) {
      toastStore.show(`Ошибка выбора папки ByeDPI: ${String(e)}`, 4000);
    }
  };

  const handleResetByeDPIDir = async () => {
    await saveByeDPIConfig(
      '',
      settings.byedpiStrategy || byedpiInfo?.selected || 'win_default',
      settings.byedpiSni || byedpiInfo?.sni || 'www.google.com',
      settings.byedpiSystemProxy !== false,
    );
    void refreshByeDPI(true);
    toastStore.show('Используется папка ByeDPI по умолчанию (byedpi рядом с .exe)', 3000);
  };

  const handleCheckByeDPIVersion = async () => {
    if (checkingByeDPIVer || updatingByeDPI) return;
    const ext = getAppExt();
    if (!ext?.CheckByeDPIUpdate) {
      toastStore.show('Доступно только в Windows-сборке', 3000);
      return;
    }
    setCheckingByeDPIVer(true);
    try {
      const info = await ext.CheckByeDPIUpdate();
      setByeDPIInfo(info);
      if (info.updateError) {
        toastStore.show(`Ошибка проверки ByeDPI: ${info.updateError}`, 3500);
      } else if (!info.found) {
        toastStore.show(`ciadpi.exe не установлен — доступна версия v${info.latestVersion || '0.17.3'}`, 3500);
      } else if (info.updateAvailable && info.latestVersion) {
        toastStore.show(`Доступна новая версия ByeDPI: v${info.latestVersion}`, 3000);
      } else {
        toastStore.show(`Установлена актуальная версия ByeDPI (v${info.installedVersion || info.latestVersion})`, 3000);
      }
    } finally {
      setCheckingByeDPIVer(false);
    }
  };

  const handleInstallOrUpdateByeDPI = async (targetVersion = '') => {
    if (updatingByeDPI) return;
    const ext = getAppExt();
    if (!ext?.InstallByeDPIVersion && !ext?.UpdateByeDPI) {
      toastStore.show('Установка ByeDPI доступна в Windows-сборке', 3000);
      return;
    }
    setUpdatingByeDPI(true);
    toastStore.show('Скачивание и распаковка ciadpi.exe с GitHub...', 3500);
    try {
      const updated = targetVersion && ext.InstallByeDPIVersion
        ? await ext.InstallByeDPIVersion(targetVersion)
        : await ext.UpdateByeDPI!();
      setByeDPIInfo(updated);
      window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
      toastStore.show(
        `ByeDPI (ciadpi.exe v${updated.installedVersion || targetVersion || '0.17.3'}) успешно установлен!`,
        3500,
      );
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка установки ByeDPI: ${msg}`, 4500);
    } finally {
      setUpdatingByeDPI(false);
    }
  };

  const handleSelectByeDPIStrategy = async (stratId: string, overrideSni?: string) => {
    // Only change SNI when explicitly requested (e.g. "Apply best pair" button from test results);
    // switching strategies manually always preserves the user's selected Fake SNI.
    const nextSni = overrideSni || settings.byedpiSni || byedpiInfo?.sni || 'www.google.com';
    const ok = await saveByeDPIConfig(
      settings.byedpiDir || '',
      stratId,
      nextSni,
      settings.byedpiSystemProxy !== false,
    );
    if (!ok) return;
    const list = byedpiInfo?.strategies || FALLBACK_BYEDPI_PRESETS;
    const found = list.find(s => s.id === stratId);
    toastStore.show(
      overrideSni
        ? `Стратегия ByeDPI применена: ${found?.name || stratId} (SNI: ${nextSni})`
        : `Стратегия ByeDPI применена: ${found?.name || stratId}`,
      2500,
    );
  };

  const handleApplyByeDPISni = async (nextSni: string) => {
    const clean = nextSni.trim().replace(/^["']+|["']+$/g, '') || 'www.google.com';
    const ok = await saveByeDPIConfig(
      settings.byedpiDir || '',
      settings.byedpiStrategy || byedpiInfo?.selected || 'win_default',
      clean,
      settings.byedpiSystemProxy !== false,
    );
    if (!ok) return;
    toastStore.show(`Fake SNI для ByeDPI применён: ${clean}`, 2500);
  };

  const handleAddByeDPISniToList = async (rawSni: string) => {
    const clean = rawSni.trim().replace(/^["']+|["']+$/g, '');
    if (!clean) {
      toastStore.show('Введите домен SNI (например: gosuslugi.ru или ???.google.com)', 3000);
      return;
    }
    setSniInput('');
    update('byedpiSni', clean);
    const ext = getAppExt();
    if (ext?.AddByeDPISNI) {
      try {
        const updated = await ext.AddByeDPISNI(clean);
        setByeDPIInfo(prev => ({
          ...updated,
          latestVersion: prev?.latestVersion || updated.latestVersion,
          updateAvailable: prev?.updateAvailable ?? updated.updateAvailable,
        }));
        setByeDPITestSnis(prev => (prev.includes(clean) ? prev : [...prev, clean]));
        window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
        toastStore.show(`SNI «${clean}» добавлен в список и выбран`, 2800);
        return;
      } catch (e) {
        toastStore.show(`Ошибка добавления SNI: ${String(e)}`, 3500);
        return;
      }
    }
    // Fallback outside Wails
    setByeDPIInfo(prev => {
      const list = prev?.sniPresets || FALLBACK_SNI_PRESETS;
      const nextList = list.includes(clean) ? list : [...list, clean];
      return prev ? { ...prev, sni: clean, sniPresets: nextList } : prev;
    });
    setByeDPITestSnis(prev => (prev.includes(clean) ? prev : [...prev, clean]));
    toastStore.show(`SNI «${clean}» добавлен в список и выбран`, 2800);
  };

  const handleDeleteByeDPISniFromList = async (targetSni: string) => {
    const currentList =
      byedpiInfo?.sniPresets && byedpiInfo.sniPresets.length > 0
        ? byedpiInfo.sniPresets
        : FALLBACK_SNI_PRESETS;
    if (currentList.length <= 1) {
      toastStore.show('В списке должен оставаться хотя бы один SNI', 3000);
      return;
    }
    const ext = getAppExt();
    if (ext?.DeleteByeDPISNI) {
      try {
        const updated = await ext.DeleteByeDPISNI(targetSni);
        setByeDPIInfo(prev => ({
          ...updated,
          latestVersion: prev?.latestVersion || updated.latestVersion,
          updateAvailable: prev?.updateAvailable ?? updated.updateAvailable,
        }));
        if (updated.sni) {
          update('byedpiSni', updated.sni);
        }
        setByeDPITestSnis(prev => {
          const filtered = prev.filter(x => x !== targetSni);
          return filtered.length > 0 ? filtered : updated.sniPresets || FALLBACK_SNI_PRESETS;
        });
        window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
        toastStore.show(`SNI «${targetSni}» удалён из списка`, 2500);
        return;
      } catch (e) {
        toastStore.show(`Ошибка удаления SNI: ${String(e)}`, 3500);
        return;
      }
    }
    const nextList = currentList.filter(x => x !== targetSni);
    const nextActive = (settings.byedpiSni || 'www.google.com') === targetSni ? nextList[0] : settings.byedpiSni;
    if (nextActive) update('byedpiSni', nextActive);
    setByeDPIInfo(prev => (prev ? { ...prev, sni: nextActive || 'www.google.com', sniPresets: nextList } : prev));
    setByeDPITestSnis(prev => {
      const filtered = prev.filter(x => x !== targetSni);
      return filtered.length > 0 ? filtered : nextList;
    });
    toastStore.show(`SNI «${targetSni}» удалён из списка`, 2500);
  };

  const handleSyncByeDPIWithByeByeDPI = async () => {
    if (syncingByeByeDPI) return;
    const ext = getAppExt();
    if (!ext?.SyncByeDPIWithByeByeDPI) {
      toastStore.show('Синхронизация с GitHub доступна в Windows-сборке', 3000);
      return;
    }
    setSyncingByeByeDPI(true);
    toastStore.show('Синхронизация стратегий и рекомендуемых SNI с romanvht/ByeByeDPI (GitHub)...', 3000);
    try {
      const res = await ext.SyncByeDPIWithByeByeDPI();
      if (res?.info) {
        setByeDPIInfo(prev => ({
          ...res.info,
          latestVersion: prev?.latestVersion || res.info.latestVersion,
          updateAvailable: prev?.updateAvailable ?? res.info.updateAvailable,
        }));
      }
      if (res?.addedSnis && res.addedSnis.length > 0) {
        setByeDPITestSnis(prev => Array.from(new Set([...prev, ...(res.addedSnis || [])])));
      }
      const addedStrats = res?.addedStrategies ?? 0;
      const addedSnisCount = res?.addedSnis?.length ?? 0;
      const note =
        addedStrats === 0 && addedSnisCount === 0
          ? `Список уже актуален: все стратегии (${res.totalStrategies}) и SNI (${res.totalSnis}) из ByeByeDPI присутствуют.`
          : `Добавлено новых стратегий: +${addedStrats}, новых SNI: +${addedSnisCount}${
              addedSnisCount > 0 ? ` (${(res.addedSnis || []).join(', ')})` : ''
            }. Старые стратегии и SNI сохранены.`;
      setLastByeDPISyncNote(note);
      window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
      toastStore.show(note, 4500);
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка синхронизации с ByeByeDPI: ${msg}`, 4500);
    } finally {
      setSyncingByeByeDPI(false);
    }
  };

  const toggleByeDPITestSni = (sni: string) => {
    setByeDPITestSnis(prev => {
      if (prev.includes(sni)) {
        if (prev.length <= 1) return prev;
        return prev.filter(x => x !== sni);
      }
      return [...prev, sni];
    });
  };

  const getCandidateTestSnis = (): string[] => {
    const curSni = settings.byedpiSni || byedpiInfo?.sni || 'www.google.com';
    if (!byedpiTestMultiSni) {
      return [curSni];
    }
    const list = byedpiTestSnis.length > 0 ? byedpiTestSnis : [curSni];
    return [curSni, ...list.filter(x => x !== curSni)];
  };

  const handleOpenNewCustomStrategy = (cloneCurrent = false) => {
    const list = byedpiInfo?.strategies || FALLBACK_BYEDPI_PRESETS;
    const curId = settings.byedpiStrategy || byedpiInfo?.selected || 'win_default';
    const cur = list.find(s => s.id === curId) || list[0];
    setEditingCustomId('');
    setCustomNameInput(cloneCurrent ? `Своя · ${(cur?.name || '').split('·')[0].trim()}` : 'Моя стратегия ByeDPI');
    setCustomArgsInput(
      cloneCurrent
        ? cur?.args || '-n {sni} -Qr -d1 -f-1 -r1+s -a1'
        : '-n {sni} -Qr -d1 -f-1 -r1+s -a1',
    );
    setCustomEditorOpen(true);
  };

  const handleEditCurrentCustomStrategy = () => {
    const list = byedpiInfo?.strategies || FALLBACK_BYEDPI_PRESETS;
    const curId = settings.byedpiStrategy || byedpiInfo?.selected || 'win_default';
    const cur = list.find(s => s.id === curId);
    if (!cur || !cur.custom) return;
    setEditingCustomId(cur.id);
    setCustomNameInput(cur.name);
    setCustomArgsInput(cur.args);
    setCustomEditorOpen(true);
  };

  const handleSaveCustomStrategy = async () => {
    const args = customArgsInput.trim();
    const name = customNameInput.trim() || 'Своя стратегия';
    if (!args) {
      toastStore.show('Введите аргументы стратегии (например: -n {sni} -Qr -d1 -f-1 -a1)', 3000);
      return;
    }
    const ext = getAppExt();
    if (!ext?.SaveByeDPICustomStrategy) {
      toastStore.show('Сохранение стратегий доступно в Windows-сборке', 3000);
      return;
    }
    try {
      const updated = await ext.SaveByeDPICustomStrategy(editingCustomId, name, args);
      setByeDPIInfo(updated);
      if (updated.selected) {
        update('byedpiStrategy', updated.selected);
      }
      setCustomEditorOpen(false);
      window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
      toastStore.show(`Стратегия «${name}» сохранена в config.json`, 3000);
    } catch (e) {
      toastStore.show(`Ошибка сохранения стратегии: ${String(e)}`, 4000);
    }
  };

  const handleDeleteCurrentCustomStrategy = async () => {
    const curId = settings.byedpiStrategy || byedpiInfo?.selected || '';
    const ext = getAppExt();
    if (!curId || !ext?.DeleteByeDPICustomStrategy) return;
    try {
      const updated = await ext.DeleteByeDPICustomStrategy(curId);
      setByeDPIInfo(updated);
      update('byedpiStrategy', updated.selected || 'win_default');
      setCustomEditorOpen(false);
      window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
      toastStore.show('Пользовательская стратегия удалена', 2500);
    } catch (e) {
      toastStore.show(`Ошибка удаления стратегии: ${String(e)}`, 3500);
    }
  };

  const handleTestCurrentByeDPI = async (forceAllSnis = false) => {
    if (testingByeDPI || updatingByeDPI) return;
    const ext = getAppExt();
    if (!ext?.TestByeDPIStrategyWithSNIs && !ext?.TestByeDPIStrategy) {
      toastStore.show('Тестирование стратегий ByeDPI доступно в Windows-сборке', 3000);
      return;
    }
    const stratId = settings.byedpiStrategy || byedpiInfo?.selected || 'win_default';
    const candidateSnis = forceAllSnis
      ? byedpiTestSnis.length > 0
        ? byedpiTestSnis
        : byedpiInfo?.sniPresets || FALLBACK_SNI_PRESETS
      : getCandidateTestSnis();
    setTestingByeDPI(true);
    try {
      const rep = ext.TestByeDPIStrategyWithSNIs
        ? await ext.TestByeDPIStrategyWithSNIs(stratId, candidateSnis, forceAllSnis)
        : await ext.TestByeDPIStrategy!(stratId);
      setByeDPIReports(prev => ({ ...prev, [rep.strategy]: rep }));
      setActiveByeDPIReport(rep);
      await refreshByeDPISummaries();
      if (rep.testedSni && rep.summary.passedChecks > 0) {
        await handleApplyByeDPISni(rep.testedSni);
      }
      const speedNote = (rep.summary.speedMbps ?? 0) > 0 ? ` · ↓ ${rep.summary.speedMbps!.toFixed(1)} Мбит/с` : '';
      toastStore.show(
        `Тест ByeDPI (${stratId}${rep.testedSni ? `, лучший SNI: ${rep.testedSni}` : ''}): ${rep.summary.passedChecks}/${rep.summary.totalChecks} · ${rep.summary.avgPingMs} мс${speedNote}`,
        4000,
      );
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка теста ByeDPI: ${msg}`, 4000);
    } finally {
      setTestingByeDPI(false);
    }
  };

  const handleTestAllByeDPI = async () => {
    if (testingByeDPI || updatingByeDPI) return;
    const ext = getAppExt();
    if (!ext?.TestAllByeDPIStrategiesWithSNIs && !ext?.TestAllByeDPIStrategies) {
      toastStore.show('Тестирование стратегий ByeDPI доступно в Windows-сборке', 3000);
      return;
    }
    const candidateSnis = getCandidateTestSnis();
    setTestingByeDPI(true);
    toastStore.show(
      candidateSnis.length > 1
        ? `Запущено тестирование всех стратегий ByeDPI с перебором ${candidateSnis.length} SNI...`
        : 'Запущено тестирование всех стратегий ByeDPI...',
      3500,
    );
    try {
      const reps = ext.TestAllByeDPIStrategiesWithSNIs
        ? await ext.TestAllByeDPIStrategiesWithSNIs(candidateSnis)
        : await ext.TestAllByeDPIStrategies!();
      if (reps && reps.length > 0) {
        setByeDPIReports(prev => {
          const next = { ...prev };
          for (const r of reps) next[r.strategy] = r;
          return next;
        });
      }
      await refreshByeDPISummaries();
      if (reps && reps.length > 0) {
        const best = reps.find(r => r.summary.best) || reps[0];
        setActiveByeDPIReport(best);
        const bestName =
          (byedpiInfo?.strategies || []).find(s => s.id === best.strategy)?.name || best.strategy;
        const speedNote = (best.summary.speedMbps ?? 0) > 0 ? `, ↓ ${best.summary.speedMbps!.toFixed(1)} Мбит/с` : '';
        toastStore.show(
          `Тестирование ByeDPI завершено. Лучшая: ${bestName} (${best.summary.passedChecks}/${best.summary.totalChecks}, ${best.summary.avgPingMs} мс${speedNote}${
            best.testedSni ? `, SNI: ${best.testedSni}` : ''
          })`,
          4500,
        );
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка тестирования ByeDPI: ${msg}`, 4000);
    } finally {
      setTestingByeDPI(false);
    }
  };

  const handleStopByeDPITests = async () => {
    try {
      await getAppExt()?.StopByeDPITests?.();
      toastStore.show('Остановка теста ByeDPI...', 2500);
    } catch {
      // ignore
    }
  };

  // ═══════════════════════════════════════════════════
  // GENERAL & MIHOMO HANDLERS
  // ═══════════════════════════════════════════════════

  const handleToggleStartMinimized = async () => {
    const next = !settings.startMinimized;
    update('startMinimized', next);
    try {
      const ext = getAppExt();
      if (ext?.SetStartMinimized) {
        await ext.SetStartMinimized(next);
      }
      toastStore.show(
        next ? 'При следующем запуске окно откроется сразу в трее' : 'Обычный запуск с открытым окном',
        3000,
      );
    } catch (e) {
      toastStore.show(`Не удалось сохранить настройку: ${String(e)}`, 3500);
    }
  };

  const handleToggleProxy = () => {
    const next = !proxyEnabled;
    update('proxyMode', next);
    if (next && !settings.proxyPort) update('proxyPort', 10808);
    const wasActive = tunnelStore.get() === 'connected' || tunnelStore.get() === 'connecting';
    if (next) {
      void enterProxyMode(splitTunnelApi, proxyPort).then(guarded => {
        window.dispatchEvent(new Event('mwpwdtt:split-changed'));
        if (wasActive) {
          requestProxyReconnect();
          toastStore.show(`Режим SOCKS5 (127.0.0.1:${proxyPort}) — переподключение...`, 3500);
        } else {
          toastStore.show(
            guarded
              ? `Режим SOCKS5 (127.0.0.1:${proxyPort}) — Split Tunneling скрыто приостановлен`
              : `Режим SOCKS5 (127.0.0.1:${proxyPort}) включён`,
            3500,
          );
        }
      });
    } else {
      void leaveProxyMode(splitTunnelApi).then(restored => {
        window.dispatchEvent(new Event('mwpwdtt:split-changed'));
        if (wasActive) {
          requestProxyReconnect();
          toastStore.show(
            restored
              ? 'Обычный режим (Split Tunneling восстановлен) — переподключение...'
              : 'Обычный режим — переподключение...',
            3500,
          );
        } else {
          toastStore.show(
            restored
              ? 'Обычный режим — прежние настройки Split Tunneling восстановлены'
              : 'Обычный режим',
            3500,
          );
        }
      });
    }
  };

  const handleCopyMihomo = async () => {
    const yaml = [
      'proxies:',
      '  - name: "PWDTT"',
      '    type: socks5',
      '    server: 127.0.0.1',
      `    port: ${proxyPort}`,
      '    udp: true',
      '',
      'rules:',
      '  - PROCESS-NAME,mwPWDTT_windows.exe,DIRECT',
    ].join('\n');
    try {
      await navigator.clipboard.writeText(yaml);
      setCopiedMihomo(true);
      toastStore.show(`Конфиг mihomo (127.0.0.1:${proxyPort}) скопирован`, 3000);
      setTimeout(() => setCopiedMihomo(false), 2000);
    } catch {
      toastStore.show('Не удалось скопировать в буфер', 3000);
    }
  };

  const handleCheckUpdate = async () => {
    if (checkingUpdate) return;
    setCheckingUpdate(true);
    try {
      const info = await CheckUpdate();
      const errMsg = (info as { error?: string })?.error;
      if (info.available) {
        window.dispatchEvent(
          new CustomEvent('mwpwdtt:show-update', {
            detail: { version: info.version, body: info.body, url: info.url, isCurrentVersion: false },
          }),
        );
      } else if (errMsg) {
        toastStore.show(`Ошибка проверки обновлений: ${errMsg}`, 4500);
      } else {
        window.dispatchEvent(
          new CustomEvent('mwpwdtt:show-update', {
            detail: {
              version: info.version || version,
              body: info.body || '',
              url: info.url || '',
              isCurrentVersion: true,
            },
          }),
        );
      }
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(msg ? `Не удалось проверить обновления: ${msg}` : 'Не удалось проверить обновления', 4000);
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleOpenUpdateLog = async () => {
    try {
      const fn = getAppExt()?.OpenUpdateLog;
      if (!fn) {
        toastStore.show('Доступно только в Windows-сборке', 3000);
        return;
      }
      await fn();
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(msg || 'Не удалось открыть лог обновления', 3500);
    }
  };

  // ═══════════════════════════════════════════════════
  // ZAPRET DERIVED STATE & SORTING
  // ═══════════════════════════════════════════════════

  const hasZapretTests = hasAnyTestResults(testSummaries);
  const zapretStrategySortMode = resolveEffectiveSortMode(
    settings.zapretStrategySort || zapretInfo?.strategySort,
    hasZapretTests,
  );

  const rawZapretStrategies =
    zapretInfo?.strategies && zapretInfo.strategies.length > 0
      ? zapretInfo.strategies
      : ['general.bat', 'general (ALT).bat', 'general (ALT2).bat', 'general (ALT3).bat'];

  const strategiesList = sortZapretStrategiesByMode(
    rawZapretStrategies,
    zapretStrategySortMode,
    testSummaries,
  );

  const handleCycleZapretStrategySort = async () => {
    const next = nextSortMode(zapretStrategySortMode);
    update('zapretStrategySort', next);
    try {
      const ext = getAppExt();
      if (ext?.SetZapretStrategySort) {
        const info = await ext.SetZapretStrategySort(next);
        setZapretInfo(prev => ({
          ...info,
          latestVersion: prev?.latestVersion || info.latestVersion,
          updateAvailable: prev?.updateAvailable ?? info.updateAvailable,
        }));
      }
    } catch {
      // ignore outside Wails
    }
    window.dispatchEvent(new Event('mwpwdtt:zapret-summaries-updated'));
    toastStore.show(`Сортировка стратегий Zapret: ${formatSortModeLabel(next)}`, 2400);
  };

  const zapretSpeedTopN = normalizeSpeedTestTopN(
    settings.zapretSpeedTestTopN ?? zapretInfo?.speedTestTopN,
  );
  const isZapretCustomTopN =
    zapretCustomTopNOpen ||
    !(SPEED_TEST_TOP_N_PRESETS as readonly number[]).includes(zapretSpeedTopN);

  const handleSelectZapretSpeedTopN = async (rawN: number, keepCustomOpen = false) => {
    const norm = normalizeSpeedTestTopN(rawN);
    setZapretCustomTopNOpen(keepCustomOpen);
    setZapretCustomTopNInput(String(norm));
    update('zapretSpeedTestTopN', norm);
    try {
      const ext = getAppExt();
      if (ext?.SetZapretSpeedTestTopN) {
        const info = await ext.SetZapretSpeedTestTopN(norm);
        setZapretInfo(prev => ({
          ...info,
          latestVersion: prev?.latestVersion || info.latestVersion,
          updateAvailable: prev?.updateAvailable ?? info.updateAvailable,
        }));
      }
    } catch {
      // ignore outside Wails
    }
    toastStore.show(`Zapret: проверка скорости соединения у ТОП-${norm} лучших стратегий`, 2500);
  };

  const currentStrategy =
    settings.zapretStrategy || zapretInfo?.selected || 'general (ALT).bat';

  const zapretInstalled = zapretInfo?.installedVersion || '';
  const zapretRecommended = zapretInfo?.recommendedVersion || '2.0.0';
  const zapretLatest = zapretInfo?.latestVersion || '';
  const canUpdateZapret =
    Boolean(zapretInfo?.found) &&
    Boolean(zapretLatest) &&
    (Boolean(zapretInfo?.updateAvailable) ||
      !zapretInstalled ||
      zapretInstalled.toLowerCase() !== zapretLatest.toLowerCase());

  const bestSummary = Object.values(testSummaries).find(s => s.best);
  const currentSummary = testSummaries[currentStrategy];

  const sortedSummaryStrategies = sortZapretStrategiesByMode(
    Array.from(new Set([...rawZapretStrategies, ...Object.keys(testSummaries)])).filter(
      st => (testSummaries[st]?.totalChecks ?? 0) > 0,
    ),
    zapretStrategySortMode,
    testSummaries,
  );

  const availableReportStrategies = sortZapretStrategiesByMode(
    Object.keys(testReports).filter(k => (testReports[k]?.targets?.length ?? 0) > 0),
    zapretStrategySortMode,
    testSummaries,
  );
  const currentReportIndex = activeReport
    ? availableReportStrategies.indexOf(activeReport.strategy)
    : -1;

  const handleStepReport = (delta: number) => {
    if (availableReportStrategies.length <= 1) return;
    const baseIdx = currentReportIndex >= 0 ? currentReportIndex : 0;
    const nextIdx =
      (baseIdx + delta + availableReportStrategies.length) % availableReportStrategies.length;
    const nextKey = availableReportStrategies[nextIdx];
    if (nextKey && testReports[nextKey]) {
      setActiveReport(testReports[nextKey]);
    }
  };

  // ═══════════════════════════════════════════════════
  // BYEDPI DERIVED STATE & SORTING
  // ═══════════════════════════════════════════════════

  const hasByeDPIStrategyTests = hasAnyTestResults(byedpiSummaries);
  const byedpiStrategySortMode = resolveEffectiveSortMode(
    settings.byedpiStrategySort || byedpiInfo?.strategySort,
    hasByeDPIStrategyTests,
  );

  const hasByeDPISniTests = hasAnyTestResults(byedpiSniSummaries);
  const byedpiSniSortMode = resolveEffectiveSortMode(
    settings.byedpiSniSort || byedpiInfo?.sniSort,
    hasByeDPISniTests,
  );

  const rawByeDPIStrategies =
    byedpiInfo?.strategies && byedpiInfo.strategies.length > 0
      ? byedpiInfo.strategies
      : FALLBACK_BYEDPI_PRESETS;

  const byedpiStrategiesList = sortByeDPIStrategiesByMode(
    rawByeDPIStrategies,
    byedpiStrategySortMode,
    byedpiSummaries,
  );

  const handleCycleByeDPIStrategySort = async () => {
    const next = nextSortMode(byedpiStrategySortMode);
    update('byedpiStrategySort', next);
    try {
      const ext = getAppExt();
      if (ext?.SetByeDPIStrategySort) {
        const info = await ext.SetByeDPIStrategySort(next);
        setByeDPIInfo(prev => ({
          ...info,
          latestVersion: prev?.latestVersion || info.latestVersion,
          updateAvailable: prev?.updateAvailable ?? info.updateAvailable,
        }));
      }
    } catch {
      // ignore outside Wails
    }
    window.dispatchEvent(new Event('mwpwdtt:byedpi-summaries-updated'));
    toastStore.show(`Сортировка стратегий ByeDPI: ${formatSortModeLabel(next)}`, 2400);
  };

  const handleCycleByeDPISniSort = async () => {
    const next = nextSortMode(byedpiSniSortMode);
    update('byedpiSniSort', next);
    try {
      const ext = getAppExt();
      if (ext?.SetByeDPISNISort) {
        const info = await ext.SetByeDPISNISort(next);
        setByeDPIInfo(prev => ({
          ...info,
          latestVersion: prev?.latestVersion || info.latestVersion,
          updateAvailable: prev?.updateAvailable ?? info.updateAvailable,
        }));
      }
    } catch {
      // ignore outside Wails
    }
    toastStore.show(`Сортировка списка Fake SNI: ${formatSortModeLabel(next)}`, 2400);
  };

  const byedpiSpeedTopN = normalizeSpeedTestTopN(
    settings.byedpiSpeedTestTopN ?? byedpiInfo?.speedTestTopN,
  );
  const isByeDPICustomTopN =
    byedpiCustomTopNOpen ||
    !(SPEED_TEST_TOP_N_PRESETS as readonly number[]).includes(byedpiSpeedTopN);

  const handleSelectByeDPISpeedTopN = async (rawN: number, keepCustomOpen = false) => {
    const norm = normalizeSpeedTestTopN(rawN);
    setByeDPICustomTopNOpen(keepCustomOpen);
    setByeDPICustomTopNInput(String(norm));
    update('byedpiSpeedTestTopN', norm);
    try {
      const ext = getAppExt();
      if (ext?.SetByeDPISpeedTestTopN) {
        const info = await ext.SetByeDPISpeedTestTopN(norm);
        setByeDPIInfo(prev => ({
          ...info,
          latestVersion: prev?.latestVersion || info.latestVersion,
          updateAvailable: prev?.updateAvailable ?? info.updateAvailable,
        }));
      }
    } catch {
      // ignore outside Wails
    }
    toastStore.show(`ByeDPI: проверка скорости соединения у ТОП-${norm} лучших стратегий`, 2500);
  };

  const currentByeDPIId =
    settings.byedpiStrategy || byedpiInfo?.selected || 'win_default';
  const currentByeDPIPreset =
    byedpiStrategiesList.find(s => s.id === currentByeDPIId) || byedpiStrategiesList[0];
  const currentByeDPISni = settings.byedpiSni || byedpiInfo?.sni || 'www.google.com';
  const rawByeDPISniPresets =
    byedpiInfo?.sniPresets && byedpiInfo.sniPresets.length > 0
      ? byedpiInfo.sniPresets
      : FALLBACK_SNI_PRESETS;
  const byedpiSniPresets = sortByeDPISnisByMode(
    rawByeDPISniPresets,
    byedpiSniSortMode,
    byedpiSniSummaries,
  );
  const byedpiSystemProxy = settings.byedpiSystemProxy !== false;

  const byedpiInstalled = byedpiInfo?.installedVersion || '';
  const byedpiRecommended = byedpiInfo?.recommendedVersion || '0.17.3';
  const byedpiLatest = byedpiInfo?.latestVersion || '';
  const canUpdateByeDPI =
    Boolean(byedpiLatest) &&
    (!byedpiInfo?.found ||
      Boolean(byedpiInfo?.updateAvailable) ||
      !byedpiInstalled ||
      byedpiInstalled.toLowerCase() !== byedpiLatest.toLowerCase());

  const bestByeDPISummary = Object.values(byedpiSummaries).find(s => s.best);
  const currentByeDPISummary = byedpiSummaries[currentByeDPIId];

  const byedpiNameById = (id: string) =>
    rawByeDPIStrategies.find(s => s.id === id)?.name || id;

  const sortedByeDPISummaryIds = byedpiStrategiesList
    .map(s => s.id)
    .concat(
      Object.keys(byedpiSummaries).filter(
        id => !rawByeDPIStrategies.some(s => s.id === id),
      ),
    )
    .filter(id => (byedpiSummaries[id]?.totalChecks ?? 0) > 0);

  const availableByeDPIReportIds = byedpiStrategiesList
    .map(s => s.id)
    .concat(
      Object.keys(byedpiReports).filter(
        id => !rawByeDPIStrategies.some(s => s.id === id),
      ),
    )
    .filter(k => (byedpiReports[k]?.targets?.length ?? 0) > 0);
  const currentByeDPIReportIndex = activeByeDPIReport
    ? availableByeDPIReportIds.indexOf(activeByeDPIReport.strategy)
    : -1;

  const handleStepByeDPIReport = (delta: number) => {
    if (availableByeDPIReportIds.length <= 1) return;
    const baseIdx = currentByeDPIReportIndex >= 0 ? currentByeDPIReportIndex : 0;
    const nextIdx =
      (baseIdx + delta + availableByeDPIReportIds.length) % availableByeDPIReportIds.length;
    const nextKey = availableByeDPIReportIds[nextIdx];
    if (nextKey && byedpiReports[nextKey]) {
      setActiveByeDPIReport(byedpiReports[nextKey]);
    }
  };

  return (
    <div className="fs-page">
      <div className="fs-header">
        <div className="fs-title-group">
          <div className="fs-app-badge">
            <img src={appIcon} alt="" draggable={false} />
            <span className="fs-app-badge-gear">
              <IconSettings2 size={11} stroke={2.4} />
            </span>
          </div>
          <div>
            <h2 className="fs-title">Настройки mwPWDTT</h2>
            <span className="fs-subtitle">
              Общие параметры, Mihomo SOCKS5, Zapret 2.0 (winws2) и ByeDPI (ciadpi)
            </span>
          </div>
        </div>
        <span className="fs-ver-pill">v{version}</span>
      </div>

      {/* Верхняя панель вкладок */}
      <div className="fs-tabs" role="tablist" aria-label="Разделы настроек форка">
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === 'general'}
          className={`fs-tab${activeTab === 'general' ? ' fs-tab--active' : ''}`}
          onClick={() => handleSwitchTab('general')}
        >
          <IconSettings2 size={15} />
          <span>Общие и Mihomo</span>
        </button>

        <button
          type="button"
          role="tab"
          aria-selected={activeTab === 'zapret'}
          className={`fs-tab${activeTab === 'zapret' ? ' fs-tab--active' : ''}`}
          onClick={() => handleSwitchTab('zapret')}
        >
          <span className={`fs-tab-dot${zapretInfo?.found ? ' fs-tab-dot--ok' : ' fs-tab-dot--warn'}`} />
          <IconBolt size={15} />
          <span>Zapret (winws2)</span>
        </button>

        <button
          type="button"
          role="tab"
          aria-selected={activeTab === 'byedpi'}
          className={`fs-tab${activeTab === 'byedpi' ? ' fs-tab--active' : ''}`}
          onClick={() => handleSwitchTab('byedpi')}
        >
          <span className={`fs-tab-dot${byedpiInfo?.found ? ' fs-tab-dot--ok' : ' fs-tab-dot--warn'}`} />
          <IconShield size={15} />
          <span>ByeDPI (ciadpi)</span>
        </button>
      </div>

      {/* ═══════════════════════════════════════════════════ */}
      {/* ВКЛАДКА 1: ОБЩИЕ И MIHOMO                          */}
      {/* ═══════════════════════════════════════════════════ */}
      {activeTab === 'general' && (
        <>
          {/* Оформление */}
          <div className="fs-card">
            <div className="fs-card-head">
              <IconPalette size={16} />
              <span>Оформление</span>
            </div>

            <div className="fs-row">
              <div className="fs-row-text">
                <span className="fs-row-label">Тема интерфейса</span>
                <span className="fs-row-desc">
                  {theme === 'auto'
                    ? `Автоматически подстраивается под тему Windows (сейчас: ${themeStore.getResolved() === 'dark' ? 'тёмная' : 'светлая'}).`
                    : 'Выберите светлую, тёмную тему или режим «Авто» по настройкам системы.'}
                </span>
              </div>
              <div className="fs-theme-seg" role="group" aria-label="Выбор темы интерфейса">
                <button
                  type="button"
                  className={`fs-theme-btn${theme === 'light' ? ' fs-theme-btn--active' : ''}`}
                  onClick={() => themeStore.set('light')}
                >
                  <IconSun size={14} />
                  Светлая
                </button>
                <button
                  type="button"
                  className={`fs-theme-btn${theme === 'dark' ? ' fs-theme-btn--active' : ''}`}
                  onClick={() => themeStore.set('dark')}
                >
                  <IconMoon size={14} />
                  Тёмная
                </button>
                <button
                  type="button"
                  className={`fs-theme-btn${theme === 'auto' ? ' fs-theme-btn--active' : ''}`}
                  onClick={() => themeStore.set('auto')}
                >
                  <IconDeviceDesktop size={14} />
                  Авто
                </button>
              </div>
            </div>
          </div>

          {/* Запуск и трей */}
          <div className="fs-card">
            <div className="fs-card-head">
              <IconRocket size={16} />
              <span>Запуск и системный трей</span>
            </div>

            <div className="fs-row">
              <div className="fs-row-text">
                <span className="fs-row-label">Автоподключение при запуске</span>
                <span className="fs-row-desc">
                  Сразу подключаться к последнему выбранному профилю (включая Zapret, ByeDPI или сервер WDTT) с текущим режимом.
                </span>
              </div>
              <button
                type="button"
                className={`fs-toggle fs-toggle--${settings.autoConnect ? 'on' : 'off'}`}
                aria-label={settings.autoConnect ? 'Отключить автоподключение' : 'Включить автоподключение'}
                onClick={() => {
                  const next = !settings.autoConnect;
                  update('autoConnect', next);
                  toastStore.show(
                    next ? 'Автоподключение при запуске включено' : 'Автоподключение при запуске выключено',
                    2500,
                  );
                }}
              />
            </div>

            <div className="fs-row">
              <div className="fs-row-text">
                <span className="fs-row-label">Запускать свёрнутым в трей</span>
                <span className="fs-row-desc">
                  Открывать программу сразу в системном трее без показа главного окна (размер окна при закрытии автоматически запоминается в config.json).
                </span>
              </div>
              <button
                type="button"
                className={`fs-toggle fs-toggle--${settings.startMinimized ? 'on' : 'off'}`}
                aria-label={settings.startMinimized ? 'Отключить запуск в трее' : 'Включить запуск в трее'}
                onClick={() => void handleToggleStartMinimized()}
              />
            </div>
          </div>

          {/* Прокси для mihomo */}
          <div className="fs-card">
            <div className="fs-card-head">
              <IconNetwork size={16} />
              <span>Прокси для mihomo (SOCKS5)</span>
            </div>

            <div className="fs-row">
              <div className="fs-row-text">
                <span className="fs-row-label">
                  Режим SOCKS5-прокси
                  <span className="fs-badge">TCP + UDP</span>
                </span>
                <span className="fs-row-desc">
                  Чистый userspace-прокси без Wintun и системных маршрутов. Полностью совместим с серверами WDTT, Zapret и ByeDPI.
                </span>
              </div>
              <button
                type="button"
                className={`fs-toggle fs-toggle--proxy fs-toggle--${proxyEnabled ? 'on' : 'off'}`}
                aria-label={proxyEnabled ? 'Отключить режим SOCKS5-прокси' : 'Включить режим SOCKS5-прокси'}
                onClick={handleToggleProxy}
              />
            </div>

            <div className="fs-proxy-box">
              <div className="fs-proxy-addr">
                <span>socks5://127.0.0.1 :</span>
                <input
                  type="number"
                  className="fs-port-input"
                  min={1024}
                  max={65535}
                  value={proxyPort}
                  onChange={e => {
                    const v = parseInt(e.target.value, 10);
                    if (!Number.isNaN(v) && v >= 1 && v <= 65535) {
                      update('proxyPort', v);
                      if (proxyEnabled && v >= 1024) {
                        void syncProxyStandbyBackend(true, v);
                      }
                    }
                  }}
                />
              </div>
              <button type="button" className="fs-btn" onClick={() => void handleCopyMihomo()}>
                {copiedMihomo ? <IconCheck size={14} /> : <IconCopy size={14} />}
                {copiedMihomo ? 'Скопировано!' : 'Копировать YAML для mihomo'}
              </button>
            </div>
          </div>

          {/* Обновления и диагностика */}
          <div className="fs-card">
            <div className="fs-card-head">
              <IconRefresh size={16} />
              <span>Обновления и диагностика</span>
            </div>

            <div className="fs-row">
              <div className="fs-row-text">
                <span className="fs-row-label">Проверить обновления</span>
                <span className="fs-row-desc">
                  Текущая версия: v{version}. Показывает доступный релиз или описание текущей версии с возможностью переустановки.
                </span>
              </div>
              <button
                type="button"
                className="fs-btn"
                disabled={checkingUpdate}
                onClick={() => void handleCheckUpdate()}
              >
                <IconRefresh size={14} className={checkingUpdate ? 'fs-spin' : undefined} />
                {checkingUpdate ? 'Проверка...' : 'Проверить сейчас'}
              </button>
            </div>

            <div className="fs-row">
              <div className="fs-row-text">
                <span className="fs-row-label">
                  Приостановить обновления
                  {isUpdatePaused && (
                    <span className="fs-badge">
                      {updatePause.skippedVersion ? `пропуск v${updatePause.skippedVersion}` : 'след. версия'}
                    </span>
                  )}
                </span>
                <span className="fs-row-desc">
                  Пропустить следующее обновление — уведомление появится снова только при выходе ещё более новой версии.
                </span>
              </div>
              <button
                type="button"
                className={`fs-toggle fs-toggle--${isUpdatePaused ? 'on' : 'off'}`}
                aria-label={isUpdatePaused ? 'Возобновить уведомления об обновлениях' : 'Приостановить обновления'}
                onClick={() => {
                  const next = !isUpdatePaused;
                  setPauseNextUpdate(next);
                  setUpdatePause(getUpdatePauseState());
                  toastStore.show(
                    next
                      ? 'Следующее обновление будет пропущено (напомним через одно)'
                      : 'Уведомления об обновлениях включены',
                    3500,
                  );
                }}
              />
            </div>

            <div className="fs-row">
              <div className="fs-row-text">
                <span className="fs-row-label">Лог последнего автообновления</span>
                <span className="fs-row-desc">Открыть файл %TEMP%\mwpwdtt-last-update.log в системном редакторе.</span>
              </div>
              <button type="button" className="fs-btn" onClick={() => void handleOpenUpdateLog()}>
                <IconFileText size={14} />
                Открыть лог
              </button>
            </div>
          </div>
        </>
      )}

      {/* ═══════════════════════════════════════════════════ */}
      {/* ВКЛАДКА 2: ZAPRET (WINWS2)                         */}
      {/* ═══════════════════════════════════════════════════ */}
      {activeTab === 'zapret' && (
        <div className="fs-card">
          <div className="fs-card-head" style={{ justifyContent: 'space-between' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <IconBolt size={16} />
              <span>Внешний Zapret (flowseal/zapret-discord-youtube)</span>
            </div>
            <button
              type="button"
              className="fs-btn"
              style={{ padding: '4px 10px', fontSize: 11.5 }}
              onClick={() => void handleOpenZapretReleases()}
              title="Открыть страницу релизов Flowseal/zapret-discord-youtube на GitHub"
            >
              <IconExternalLink size={13} />
              Релизы на GitHub
            </button>
          </div>

          <div className="fs-row">
            <div className="fs-row-text">
              <span className="fs-row-label">
                Папка Zapret
                <span className="fs-badge">
                  {zapretInfo?.found
                    ? `найден ${zapretInfo.winwsPath?.toLowerCase().endsWith('winws2.exe') ? 'winws2.exe' : 'winws.exe'} · стратегий: ${zapretInfo.strategies.length}`
                    : 'ожидание папки'}
                </span>
              </span>
              <span className="fs-row-desc">
                Полная поддержка Zapret v2.0.0 (winws2.exe + lua) и v1.x (winws.exe). По умолчанию ищется в папке с самой программой (или в подпапке zapret) и запускается скрыто без окон консоли.
              </span>
            </div>
          </div>

          <div className="fs-proxy-box">
            <div className="fs-proxy-addr" style={{ flex: 1, minWidth: 200 }}>
              <IconFolder size={15} />
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {settings.zapretDir || zapretInfo?.resolvedDir || 'По умолчанию (папка программы)'}
              </span>
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button type="button" className="fs-btn" onClick={() => void handlePickZapretDir()}>
                <IconFolder size={14} />
                Выбрать папку...
              </button>
              {settings.zapretDir && (
                <button type="button" className="fs-btn" onClick={() => void handleResetZapretDir()}>
                  Авто (рядом с .exe)
                </button>
              )}
              <button type="button" className="fs-btn" onClick={() => void handleCheckZapretVersion()} disabled={checkingZapretVer || updatingZapret}>
                <IconRefresh size={14} className={checkingZapretVer ? 'fs-spin' : undefined} />
                {checkingZapretVer ? 'Проверка...' : 'Проверить'}
              </button>
            </div>
          </div>

          <div
            className="fs-proxy-box"
            style={{
              flexDirection: 'column',
              alignItems: 'stretch',
              gap: 10,
            }}
          >
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
                gap: 10,
              }}
            >
              <div>
                <div style={{ fontSize: 11, opacity: 0.72 }}>Текущая версия</div>
                <div style={{ fontSize: 13, fontWeight: 700, fontFamily: 'monospace', marginTop: 2 }}>
                  {zapretInstalled || (zapretInfo?.found ? 'неизвестна' : 'не установлена')}
                </div>
              </div>
              <div>
                <div style={{ fontSize: 11, opacity: 0.72 }}>Рекомендуемая</div>
                <div
                  style={{
                    fontSize: 13,
                    fontWeight: 700,
                    fontFamily: 'monospace',
                    marginTop: 2,
                    color: '#3b82f6',
                  }}
                >
                  {zapretRecommended}
                </div>
              </div>
              <div>
                <div style={{ fontSize: 11, opacity: 0.72 }}>Последняя (GitHub)</div>
                <div
                  style={{
                    fontSize: 13,
                    fontWeight: 700,
                    fontFamily: 'monospace',
                    marginTop: 2,
                    color: canUpdateZapret ? '#f59e0b' : '#10b981',
                  }}
                >
                  {checkingZapretVer ? '...' : zapretLatest || '—'}
                </div>
              </div>
            </div>

            <div
              style={{
                display: 'flex',
                flexWrap: 'wrap',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                paddingTop: 8,
                borderTop: '1px solid rgba(148, 163, 184, 0.2)',
              }}
            >
              <span style={{ fontSize: 11, opacity: 0.78 }}>
                {canUpdateZapret
                  ? `Доступно обновление Zapret (${zapretInstalled || 'текущая'} → ${zapretLatest}). Совместимо с вашим .ps1 скриптом, zapret.version и бэкапом zapret_backup.`
                  : 'Установлена актуальная версия Zapret (синхронизировано с zapret.version).'}
              </span>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                {canUpdateZapret && (
                  <button
                    type="button"
                    className="fs-btn"
                    disabled={updatingZapret}
                    onClick={() => void handleUpdateZapret()}
                    style={{
                      background: '#2563eb',
                      color: '#ffffff',
                      borderColor: '#2563eb',
                    }}
                  >
                    <IconRefresh size={14} className={updatingZapret ? 'fs-spin' : undefined} />
                    {updatingZapret ? 'Установка...' : `Обновить до v${zapretLatest}`}
                  </button>
                )}
                <button
                  type="button"
                  className="fs-btn"
                  disabled={updatingZapret}
                  onClick={() => void handleInstallRecommendedZapret()}
                  title={`Скачать с GitHub и начисто установить рекомендуемую версию v${zapretRecommended} с записью в zapret.version`}
                >
                  <IconRefresh size={14} className={updatingZapret ? 'fs-spin' : undefined} />
                  {updatingZapret
                    ? 'Установка...'
                    : zapretInstalled === zapretRecommended
                      ? `Переустановить v${zapretRecommended} (рек.)`
                      : `Установить v${zapretRecommended} (рек.)`}
                </button>
              </div>
            </div>
          </div>

          <div className="fs-row">
            <div className="fs-row-text">
              <span className="fs-row-label">
                Стратегия (.bat)
                {currentSummary && currentSummary.totalChecks > 0 && (
                  <span
                    className="fs-badge"
                    style={{
                      color: currentSummary.successRate >= 80 ? '#10b981' : currentSummary.successRate >= 50 ? '#f59e0b' : '#ef4444',
                      background:
                        currentSummary.successRate >= 80
                          ? 'rgba(16, 185, 129, 0.14)'
                          : currentSummary.successRate >= 50
                            ? 'rgba(245, 158, 11, 0.14)'
                            : 'rgba(239, 68, 68, 0.14)',
                      borderColor:
                        currentSummary.successRate >= 80
                          ? 'rgba(16, 185, 129, 0.35)'
                          : currentSummary.successRate >= 50
                            ? 'rgba(245, 158, 11, 0.35)'
                            : 'rgba(239, 68, 68, 0.35)',
                    }}
                  >
                    ✓ {currentSummary.passedChecks}/{currentSummary.totalChecks} · {currentSummary.avgPingMs} мс
                    {(currentSummary.speedMbps ?? 0) > 0 ? ` · ↓ ${currentSummary.speedMbps!.toFixed(1)} Мбит/с` : ''}
                  </span>
                )}
              </span>
              <span className="fs-row-desc">
                Выбранная стратегия и порядок сортировки сохраняются в config.json. При включённом «Прокси mihomo» трафик из 127.0.0.1:{proxyPort} также проходит через Zapret.
              </span>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', justifyContent: 'flex-end' }}>
              <button
                type="button"
                className={`fs-btn fs-sort-btn${zapretStrategySortMode === 'test' ? ' fs-sort-btn--test' : ''}`}
                onClick={() => void handleCycleZapretStrategySort()}
                title="Переключить сортировку списка стратегий Zapret (По умолчанию / По алфавиту / По результатам тестов)"
              >
                <IconArrowsSort size={14} />
                <span>{formatSortModeLabel(zapretStrategySortMode)}</span>
              </button>
              <select
                className="fs-port-input"
                style={{ width: 280, fontFamily: 'inherit' }}
                value={currentStrategy}
                onChange={e => void handleSelectZapretStrategy(e.target.value)}
              >
                {strategiesList.map(st => (
                  <option key={st} value={st}>
                    {formatZapretStrategyLabel(st, testSummaries, false)}
                  </option>
                ))}
              </select>
            </div>
          </div>

          {/* Встроенное тестирование стратегий Zapret */}
          <div
            className="fs-proxy-box"
            style={{
              flexDirection: 'column',
              alignItems: 'stretch',
              gap: 10,
            }}
          >
            <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
              <div>
                <div style={{ fontSize: 12.5, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <span>Тестирование стратегий Zapret (HTTP / TLS 1.2 / TLS 1.3 / Ping / Скорость)</span>
                  {bestSummary && (
                    <span
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: 4,
                        fontSize: 11,
                        fontWeight: 600,
                        padding: '2px 7px',
                        borderRadius: 6,
                        color: '#10b981',
                        background: 'rgba(16, 185, 129, 0.14)',
                        border: '1px solid rgba(16, 185, 129, 0.35)',
                      }}
                    >
                      <IconTrophy size={12} />
                      Лучшая: {bestSummary.strategy.replace(/\.bat$/i, '')} ({bestSummary.passedChecks}/{bestSummary.totalChecks} · {bestSummary.avgPingMs} мс
                      {(bestSummary.speedMbps ?? 0) > 0 ? ` · ↓ ${bestSummary.speedMbps!.toFixed(1)} Мбит/с` : ''})
                    </span>
                  )}
                </div>
                <div style={{ fontSize: 11.5, opacity: 0.75, marginTop: 2 }}>
                  Проверяет доступность Discord, YouTube, Google, Cloudflare и DNS из utils\targets.txt, а после теста автоматически замеряет скорость соединения у ТОП-{zapretSpeedTopN} лучших стратегий.
                </div>
              </div>

              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                {!testingZapret ? (
                  <>
                    <button
                      type="button"
                      className="fs-btn"
                      onClick={() => void handleTestCurrentStrategy()}
                      disabled={!zapretInfo?.found || updatingZapret}
                    >
                      <IconPlayerPlay size={14} />
                      Тест текущей
                    </button>
                    <button
                      type="button"
                      className="fs-btn"
                      onClick={() => void handleTestAllStrategies()}
                      disabled={!zapretInfo?.found || updatingZapret}
                      style={{
                        background: 'rgba(59, 130, 246, 0.14)',
                        borderColor: 'rgba(59, 130, 246, 0.45)',
                      }}
                    >
                      <IconPlayerPlay size={14} />
                      Протестировать все ({strategiesList.length})
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    className="fs-btn"
                    onClick={() => void handleStopTests()}
                    style={{
                      background: 'rgba(239, 68, 68, 0.16)',
                      color: '#ef4444',
                      borderColor: 'rgba(239, 68, 68, 0.4)',
                    }}
                  >
                    <IconPlayerStop size={14} />
                    Остановить тест
                  </button>
                )}
              </div>
            </div>

            {/* Выбор N лучших стратегий для проверки скорости после теста Zapret */}
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                flexWrap: 'wrap',
                gap: 8,
                padding: '7px 10px',
                borderRadius: 8,
                background: 'var(--bg-2)',
                border: '1px solid var(--border)',
              }}
            >
              <span style={{ fontSize: 12, fontWeight: 600 }}>
                Проверка скорости соединения после теста у N лучших результатов:
              </span>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                {SPEED_TEST_TOP_N_PRESETS.map(presetN => {
                  const active = !zapretCustomTopNOpen && zapretSpeedTopN === presetN;
                  return (
                    <button
                      key={presetN}
                      type="button"
                      disabled={testingZapret}
                      className={`fs-sni-pill${active ? ' fs-sni-pill--active' : ''}`}
                      onClick={() => void handleSelectZapretSpeedTopN(presetN, false)}
                      title={
                        presetN === 5
                          ? 'По умолчанию: проверять скорость у 5 лучших стратегий'
                          : `Проверять скорость у ${presetN} лучших стратегий`
                      }
                    >
                      ТОП-{presetN}
                      {presetN === 5 ? ' (по умолч.)' : ''}
                    </button>
                  );
                })}
                <button
                  type="button"
                  disabled={testingZapret}
                  className={`fs-sni-pill${isZapretCustomTopN ? ' fs-sni-pill--active' : ''}`}
                  onClick={() => {
                    setZapretCustomTopNOpen(true);
                    setZapretCustomTopNInput(String(zapretSpeedTopN));
                  }}
                  title="Указать своё количество лучших стратегий N (от 1 до 100)"
                >
                  Своё{!(SPEED_TEST_TOP_N_PRESETS as readonly number[]).includes(zapretSpeedTopN) ? ` (${zapretSpeedTopN})` : ''}
                </button>
                {isZapretCustomTopN && (
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                    <input
                      type="number"
                      className="fs-port-input"
                      style={{ width: 64, padding: '2px 6px', fontSize: 11.5 }}
                      min={1}
                      max={100}
                      disabled={testingZapret}
                      value={zapretCustomTopNInput || String(zapretSpeedTopN)}
                      onChange={e => setZapretCustomTopNInput(e.target.value)}
                      onKeyDown={e => {
                        if (e.key === 'Enter') {
                          const parsed = parseInt(zapretCustomTopNInput, 10);
                          if (!Number.isNaN(parsed) && parsed >= 1) {
                            void handleSelectZapretSpeedTopN(parsed, true);
                          }
                        }
                      }}
                    />
                    <button
                      type="button"
                      disabled={testingZapret}
                      className="fs-sni-pill fs-sni-pill--active"
                      onClick={() => {
                        const parsed = parseInt(zapretCustomTopNInput || String(zapretSpeedTopN), 10);
                        if (!Number.isNaN(parsed) && parsed >= 1) {
                          void handleSelectZapretSpeedTopN(parsed, true);
                        }
                      }}
                    >
                      ОК
                    </button>
                  </div>
                )}
              </div>
            </div>

            {testingZapret && testProgress && (
              <div
                style={{
                  fontSize: 12,
                  fontFamily: 'monospace',
                  padding: '7px 10px',
                  borderRadius: 8,
                  background: 'rgba(59, 130, 246, 0.12)',
                  border: '1px solid rgba(59, 130, 246, 0.3)',
                  color: '#3b82f6',
                }}
              >
                [{testProgress.currentIndex}/{testProgress.totalStrategies}] {testProgress.phase}
              </div>
            )}

            {sortedSummaryStrategies.length > 0 && (
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                {sortedSummaryStrategies.map(st => {
                  const sm = testSummaries[st];
                  if (!sm || sm.totalChecks <= 0) return null;
                  const isSelected = activeReport?.strategy === st || (!activeReport && st === currentStrategy);
                  return (
                    <button
                      key={st}
                      type="button"
                      className="fs-btn"
                      style={{
                        padding: '4px 8px',
                        fontSize: 11,
                        fontFamily: 'monospace',
                        borderColor: isSelected ? '#3b82f6' : undefined,
                        background: isSelected ? 'rgba(59, 130, 246, 0.14)' : undefined,
                      }}
                      onClick={() => {
                        if (testReports[st]) {
                          setActiveReport(testReports[st]);
                        }
                        void handleSelectZapretStrategy(st);
                      }}
                      title={`Показать отчёт и выбрать стратегию ${st}`}
                    >
                      {sm.best ? '★ ' : ''}
                      {st.replace(/\.bat$/i, '')}:{' '}
                      <span style={{ color: sm.successRate >= 80 ? '#10b981' : sm.successRate >= 50 ? '#f59e0b' : '#ef4444' }}>
                        {sm.passedChecks}/{sm.totalChecks}
                      </span>{' '}
                      · <span style={{ color: '#06b6d4' }}>{sm.avgPingMs} мс</span>
                      {(sm.speedMbps ?? 0) > 0 && (
                        <>
                          {' '}
                          · <span style={{ color: '#10b981', fontWeight: 700 }}>↓ {sm.speedMbps!.toFixed(1)} Мбит/с</span>
                        </>
                      )}
                    </button>
                  );
                })}
              </div>
            )}

            {activeReport && activeReport.targets && activeReport.targets.length > 0 && (
              <div
                style={{
                  borderRadius: 9,
                  padding: '10px 12px',
                  background: '#0f172a',
                  color: '#e2e8f0',
                  fontFamily: 'monospace',
                  fontSize: 11.5,
                  maxHeight: 270,
                  overflowY: 'auto',
                  border: '1px solid rgba(148, 163, 184, 0.25)',
                }}
              >
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    flexWrap: 'wrap',
                    gap: 8,
                    paddingBottom: 6,
                    marginBottom: 6,
                    borderBottom: '1px solid rgba(148, 163, 184, 0.2)',
                    color: '#94a3b8',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      onClick={() => handleStepReport(-1)}
                      disabled={availableReportStrategies.length <= 1}
                      title="Предыдущий отчёт теста"
                      aria-label="Предыдущий отчёт теста"
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        width: 24,
                        height: 22,
                        borderRadius: 5,
                        border: '1px solid rgba(148, 163, 184, 0.35)',
                        background: 'rgba(30, 41, 59, 0.9)',
                        color: availableReportStrategies.length > 1 ? '#f8fafc' : '#475569',
                        cursor: availableReportStrategies.length > 1 ? 'pointer' : 'default',
                        padding: 0,
                      }}
                    >
                      <IconChevronLeft size={14} />
                    </button>
                    <button
                      type="button"
                      onClick={() => handleStepReport(1)}
                      disabled={availableReportStrategies.length <= 1}
                      title="Следующий отчёт теста"
                      aria-label="Следующий отчёт теста"
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        width: 24,
                        height: 22,
                        borderRadius: 5,
                        border: '1px solid rgba(148, 163, 184, 0.35)',
                        background: 'rgba(30, 41, 59, 0.9)',
                        color: availableReportStrategies.length > 1 ? '#f8fafc' : '#475569',
                        cursor: availableReportStrategies.length > 1 ? 'pointer' : 'default',
                        padding: 0,
                      }}
                    >
                      <IconChevronRight size={14} />
                    </button>
                    {availableReportStrategies.length > 0 && (
                      <span
                        style={{
                          fontSize: 10.5,
                          padding: '1px 6px',
                          borderRadius: 4,
                          background: 'rgba(59, 130, 246, 0.18)',
                          color: '#93c5fd',
                          border: '1px solid rgba(59, 130, 246, 0.35)',
                        }}
                      >
                        {currentReportIndex >= 0 ? currentReportIndex + 1 : 1}/{availableReportStrategies.length}
                      </span>
                    )}
                    <span style={{ fontWeight: 700, color: '#f8fafc' }}>
                      Отчёт: {activeReport.strategy} (HTTP OK: {activeReport.summary.httpOk}, ERR: {activeReport.summary.httpErr}, UNSUP: {activeReport.summary.httpUnsup})
                    </span>
                  </div>
                  <span style={{ color: '#38bdf8' }}>
                    Успешно: {activeReport.summary.passedChecks}/{activeReport.summary.totalChecks} ({activeReport.summary.successRate}%) · Ср. пинг: {activeReport.summary.avgPingMs} мс
                    {(activeReport.summary.speedMbps ?? 0) > 0 ? ` · Скорость: ↓ ${activeReport.summary.speedMbps!.toFixed(1)} Мбит/с` : ''}
                  </span>
                </div>

                <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                  {activeReport.targets.map(t => (
                    <div
                      key={t.name}
                      style={{
                        display: 'grid',
                        gridTemplateColumns: 'minmax(150px, 1.3fr) minmax(230px, 2fr) 95px',
                        alignItems: 'center',
                        gap: 8,
                        padding: '2px 0',
                      }}
                    >
                      <span style={{ color: '#f1f5f9', fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        {t.name}
                      </span>

                      {t.isUrl ? (
                        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                          {[
                            { label: 'HTTP', val: t.httpStatus },
                            { label: 'TLS1.2', val: t.tls12 },
                            { label: 'TLS1.3', val: t.tls13 },
                          ].map(item => {
                            const st = tokenBadgeStyle(item.val);
                            return (
                              <span
                                key={item.label}
                                style={{
                                  padding: '1px 6px',
                                  borderRadius: 4,
                                  fontSize: 10.5,
                                  fontWeight: 700,
                                  color: st.color,
                                  background: st.bg,
                                  border: `1px solid ${st.border}`,
                                }}
                              >
                                {item.label}:{item.val || 'ERR'}
                              </span>
                            );
                          })}
                        </div>
                      ) : (
                        <span style={{ color: '#64748b', fontSize: 11 }}>ICMP / TCP DNS probe</span>
                      )}

                      <span
                        style={{
                          textAlign: 'right',
                          fontWeight: 700,
                          color: t.pingMs >= 0 ? '#22d3ee' : '#f59e0b',
                        }}
                      >
                        Ping: {t.pingText}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* ═══════════════════════════════════════════════════ */}
      {/* ВКЛАДКА 3: BYEDPI (CIADPI)                         */}
      {/* ═══════════════════════════════════════════════════ */}
      {activeTab === 'byedpi' && (
        <div className="fs-card">
          <div className="fs-card-head" style={{ justifyContent: 'space-between' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <IconShield size={16} />
              <span>ByeDPI (hufrea/byedpi · ciadpi.exe + пресеты ByeByeDPI)</span>
            </div>
            <button
              type="button"
              className="fs-btn"
              style={{ padding: '4px 10px', fontSize: 11.5 }}
              onClick={() => void handleOpenByeDPIReleases()}
              title="Открыть страницу релизов hufrea/byedpi на GitHub"
            >
              <IconExternalLink size={13} />
              Релизы на GitHub
            </button>
          </div>

          <div className="fs-row">
            <div className="fs-row-text">
              <span className="fs-row-label">
                Папка ByeDPI (ciadpi.exe)
                <span className="fs-badge">
                  {byedpiInfo?.found
                    ? `ciadpi.exe найден · пресетов: ${byedpiStrategiesList.length}`
                    : 'ciadpi.exe не установлен'}
                </span>
              </span>
              <span className="fs-row-desc">
                Альтернативный DPI-обход без драйвера WinDivert. Доступен на главном экране как встроенный сервер «ByeDPI», работает и с «Прокси mihomo» (127.0.0.1:{proxyPort}), и самостоятельно через системный прокси Windows.
              </span>
            </div>
          </div>

          <div className="fs-proxy-box">
            <div className="fs-proxy-addr" style={{ flex: 1, minWidth: 200 }}>
              <IconFolder size={15} />
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {settings.byedpiDir || byedpiInfo?.resolvedDir || 'По умолчанию (папка byedpi рядом с .exe)'}
              </span>
            </div>
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button type="button" className="fs-btn" onClick={() => void handlePickByeDPIDir()}>
                <IconFolder size={14} />
                Выбрать папку...
              </button>
              {settings.byedpiDir && (
                <button type="button" className="fs-btn" onClick={() => void handleResetByeDPIDir()}>
                  Авто
                </button>
              )}
              <button
                type="button"
                className="fs-btn"
                onClick={() => void handleCheckByeDPIVersion()}
                disabled={checkingByeDPIVer || updatingByeDPI}
              >
                <IconRefresh size={14} className={checkingByeDPIVer ? 'fs-spin' : undefined} />
                {checkingByeDPIVer ? 'Проверка...' : 'Проверить'}
              </button>
            </div>
          </div>

          {/* Версия и установка ciadpi.exe в 1 клик */}
          <div
            className="fs-proxy-box"
            style={{
              flexDirection: 'column',
              alignItems: 'stretch',
              gap: 10,
            }}
          >
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(3, minmax(0, 1fr))',
                gap: 10,
              }}
            >
              <div>
                <div style={{ fontSize: 11, opacity: 0.72 }}>Текущая версия</div>
                <div style={{ fontSize: 13, fontWeight: 700, fontFamily: 'monospace', marginTop: 2 }}>
                  {byedpiInfo?.found ? byedpiInstalled || 'установлена' : 'не установлена'}
                </div>
              </div>
              <div>
                <div style={{ fontSize: 11, opacity: 0.72 }}>Рекомендуемая</div>
                <div
                  style={{
                    fontSize: 13,
                    fontWeight: 700,
                    fontFamily: 'monospace',
                    marginTop: 2,
                    color: '#10b981',
                  }}
                >
                  {byedpiRecommended}
                </div>
              </div>
              <div>
                <div style={{ fontSize: 11, opacity: 0.72 }}>Последняя (GitHub)</div>
                <div
                  style={{
                    fontSize: 13,
                    fontWeight: 700,
                    fontFamily: 'monospace',
                    marginTop: 2,
                    color: canUpdateByeDPI ? '#f59e0b' : '#10b981',
                  }}
                >
                  {checkingByeDPIVer ? '...' : byedpiLatest || byedpiRecommended}
                </div>
              </div>
            </div>

            <div
              style={{
                display: 'flex',
                flexWrap: 'wrap',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                paddingTop: 8,
                borderTop: '1px solid rgba(148, 163, 184, 0.2)',
              }}
            >
              <span style={{ fontSize: 11, opacity: 0.78 }}>
                {!byedpiInfo?.found
                  ? 'Скачайте официальный ciadpi.exe (byedpi-17.3-x86_64-w64.zip) в один клик прямо с GitHub.'
                  : canUpdateByeDPI
                    ? `Доступна новая версия ByeDPI (${byedpiInstalled || 'текущая'} → ${byedpiLatest}).`
                    : 'Установлена актуальная версия ciadpi.exe.'}
              </span>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                <button
                  type="button"
                  className="fs-btn"
                  disabled={updatingByeDPI}
                  onClick={() => void handleInstallOrUpdateByeDPI(byedpiRecommended)}
                  style={
                    !byedpiInfo?.found || canUpdateByeDPI
                      ? {
                          background: '#10b981',
                          color: '#ffffff',
                          borderColor: '#10b981',
                        }
                      : undefined
                  }
                >
                  <IconRefresh size={14} className={updatingByeDPI ? 'fs-spin' : undefined} />
                  {updatingByeDPI
                    ? 'Скачивание...'
                    : !byedpiInfo?.found
                      ? `Установить ByeDPI v${byedpiRecommended}`
                      : canUpdateByeDPI
                        ? `Обновить до v${byedpiLatest || byedpiRecommended}`
                        : `Переустановить v${byedpiRecommended}`}
                </button>
              </div>
            </div>
          </div>

          {/* Системный прокси Windows в обычном режиме */}
          <div className="fs-row">
            <div className="fs-row-text">
              <span className="fs-row-label">
                Системный прокси Windows (когда mihomo выключен)
                <span className="fs-badge">Авто-возврат</span>
              </span>
              <span className="fs-row-desc">
                Когда «Прокси mihomo» выключен, подключение к серверу ByeDPI автоматически включает системный прокси Windows (127.0.0.1:{proxyPort}, SOCKS5 + HTTP CONNECT) для браузеров и приложений, а при отключении возвращает исходные настройки.
              </span>
            </div>
            <button
              type="button"
              className={`fs-toggle fs-toggle--${byedpiSystemProxy ? 'on' : 'off'}`}
              aria-label="Системный прокси Windows для ByeDPI"
              onClick={() => {
                const next = !byedpiSystemProxy;
                void saveByeDPIConfig(
                  settings.byedpiDir || '',
                  currentByeDPIId,
                  currentByeDPISni,
                  next,
                );
                toastStore.show(
                  next
                    ? 'Системный прокси Windows для ByeDPI включён'
                    : 'Системный прокси Windows для ByeDPI отключён (только порт 127.0.0.1:' + proxyPort + ')',
                  2800,
                );
              }}
            />
          </div>

          {/* Выбор и настройка Fake SNI ({sni}) */}
          <div
            className="fs-proxy-box"
            style={{
              flexDirection: 'column',
              alignItems: 'stretch',
              gap: 10,
            }}
          >
            <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
              <div>
                <div style={{ fontSize: 12.5, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <span>Домен Fake SNI (-n {'{sni}'} / --fake-sni)</span>
                  <span className="fs-badge" style={{ color: '#10b981', background: 'rgba(16, 185, 129, 0.14)', borderColor: 'rgba(16, 185, 129, 0.35)' }}>
                    {currentByeDPISni}
                  </span>
                  <span style={{ fontSize: 11, opacity: 0.7 }}>
                    в списке: {byedpiSniPresets.length}
                  </span>
                </div>
                <div style={{ fontSize: 11.5, opacity: 0.75, marginTop: 2 }}>
                  Подставляется вместо <code>{'{sni}'}</code> во все стратегии с Fake-пакетами (<code>[SNI]</code>). На плашках показаны краткие результаты последнего теста для сравнения.
                </div>
              </div>

              <div style={{ display: 'flex', gap: 6, alignItems: 'center', flexWrap: 'wrap' }}>
                <button
                  type="button"
                  className={`fs-btn fs-sort-btn${byedpiSniSortMode === 'test' ? ' fs-sort-btn--test' : ''}`}
                  onClick={() => void handleCycleByeDPISniSort()}
                  title="Переключить сортировку списка Fake SNI (По умолчанию / По алфавиту / По результатам тестов)"
                >
                  <IconArrowsSort size={14} />
                  <span>{formatSortModeLabel(byedpiSniSortMode)}</span>
                </button>
                <input
                  type="text"
                  className="fs-text-input"
                  style={{ width: 205 }}
                  placeholder="Новый SNI (напр. www.iana.org)"
                  value={sniInput}
                  onChange={e => setSniInput(e.target.value)}
                  onKeyDown={e => {
                    if (e.key === 'Enter') void handleAddByeDPISniToList(sniInput);
                  }}
                />
                <button
                  type="button"
                  className="fs-btn"
                  onClick={() => void handleAddByeDPISniToList(sniInput)}
                  style={{ background: 'rgba(16, 185, 129, 0.14)', borderColor: 'rgba(16, 185, 129, 0.42)' }}
                >
                  <IconPlus size={14} />
                  Добавить SNI
                </button>
              </div>
            </div>

            <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              {byedpiSniPresets.map(presetSni => {
                const isActive = currentByeDPISni.toLowerCase() === presetSni.toLowerCase();
                const sniSum = getByeDPISniSummary(presetSni, byedpiSniSummaries);
                const hasSniTest = Boolean(sniSum && sniSum.totalChecks > 0);
                const sniColor =
                  !sniSum || sniSum.totalChecks <= 0
                    ? undefined
                    : sniSum.successRate >= 80
                      ? '#10b981'
                      : sniSum.successRate >= 50
                        ? '#f59e0b'
                        : '#ef4444';
                return (
                  <div
                    key={presetSni}
                    className={`fs-sni-chip${isActive ? ' fs-sni-chip--active' : ''}`}
                  >
                    <button
                      type="button"
                      className="fs-sni-chip-btn"
                      onClick={() => void handleApplyByeDPISni(presetSni)}
                      title={
                        hasSniTest && sniSum
                          ? `Выбрать ${presetSni} · Тест: ${sniSum.passedChecks}/${sniSum.totalChecks} (${sniSum.successRate}%)${
                              sniSum.avgPingMs > 0 ? `, ср. пинг ${sniSum.avgPingMs} мс` : ''
                            }`
                          : `Выбрать ${presetSni} в качестве текущего Fake SNI`
                      }
                    >
                      {sniSum?.best ? '★ ' : ''}
                      <span>{presetSni}</span>
                      {hasSniTest && sniSum && (
                        <span className="fs-sni-chip-metric" style={{ color: sniColor }}>
                          ✓ {sniSum.passedChecks}/{sniSum.totalChecks}
                          {sniSum.avgPingMs > 0 ? ` · ${sniSum.avgPingMs} мс` : ''}
                        </span>
                      )}
                    </button>
                    <button
                      type="button"
                      className="fs-sni-chip-del"
                      disabled={byedpiSniPresets.length <= 1}
                      onClick={() => void handleDeleteByeDPISniFromList(presetSni)}
                      title={`Удалить ${presetSni} из списка SNI`}
                      aria-label={`Удалить SNI ${presetSni}`}
                    >
                      <IconX size={12} />
                    </button>
                  </div>
                );
              })}
            </div>
          </div>

          {/* Выбор пресета стратегии и конструктор своих стратегий */}
          <div
            className="fs-proxy-box"
            style={{
              flexDirection: 'column',
              alignItems: 'stretch',
              gap: 10,
            }}
          >
            <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
              <div style={{ flex: 1, minWidth: 220 }}>
                <div style={{ fontSize: 12.5, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                  <span>Стратегия ByeDPI (пресеты ByeByeDPI и пользовательские)</span>
                  {currentByeDPISummary && currentByeDPISummary.totalChecks > 0 && (
                    <span
                      className="fs-badge"
                      style={{
                        color: currentByeDPISummary.successRate >= 80 ? '#10b981' : currentByeDPISummary.successRate >= 50 ? '#f59e0b' : '#ef4444',
                        background:
                          currentByeDPISummary.successRate >= 80
                            ? 'rgba(16, 185, 129, 0.14)'
                            : currentByeDPISummary.successRate >= 50
                              ? 'rgba(245, 158, 11, 0.14)'
                              : 'rgba(239, 68, 68, 0.14)',
                      }}
                    >
                      ✓ {currentByeDPISummary.passedChecks}/{currentByeDPISummary.totalChecks} · {currentByeDPISummary.avgPingMs} мс
                      {(currentByeDPISummary.speedMbps ?? 0) > 0 ? ` · ↓ ${currentByeDPISummary.speedMbps!.toFixed(1)} Мбит/с` : ''}
                    </span>
                  )}
                </div>
                <div style={{ fontSize: 11.5, opacity: 0.75, marginTop: 2 }}>
                  Включает 60 адаптированных под Windows стратегий из romanvht/ByeByeDPI и конструктор своих стратегий. Порядок сортировки и результаты тестов сохраняются в config.json.
                </div>
              </div>

              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', justifyContent: 'flex-end' }}>
                <button
                  type="button"
                  className={`fs-btn fs-sort-btn${byedpiStrategySortMode === 'test' ? ' fs-sort-btn--test' : ''}`}
                  onClick={() => void handleCycleByeDPIStrategySort()}
                  title="Переключить сортировку списка стратегий ByeDPI (По умолчанию / По алфавиту / По результатам тестов)"
                >
                  <IconArrowsSort size={14} />
                  <span>{formatSortModeLabel(byedpiStrategySortMode)}</span>
                </button>
                <select
                  className="fs-port-input"
                  style={{ width: 340, maxWidth: '100%', fontFamily: 'inherit' }}
                  value={currentByeDPIId}
                  onChange={e => void handleSelectByeDPIStrategy(e.target.value)}
                >
                  {byedpiStrategiesList.map(st => (
                    <option key={st.id} value={st.id}>
                      {formatByeDPIStrategyLabel(st, byedpiSummaries)}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <div
              style={{
                fontSize: 11.5,
                fontFamily: 'monospace',
                padding: '7px 10px',
                borderRadius: 8,
                background: 'var(--bg-2)',
                border: '1px solid var(--border)',
                color: 'var(--text-2)',
                wordBreak: 'break-all',
              }}
            >
              <span style={{ opacity: 0.65 }}>Команда запуска: </span>
              <code>
                ciadpi.exe -i 127.0.0.1 -p 18089{' '}
                {byedpiInfo?.effectiveArgs ||
                  (currentByeDPIPreset?.args || '').replace(/\{sni\}/gi, currentByeDPISni)}
              </code>
            </div>

            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
              <button
                type="button"
                className="fs-btn"
                onClick={() => handleOpenNewCustomStrategy(false)}
              >
                <IconPlus size={14} />
                Создать свою стратегию
              </button>
              <button
                type="button"
                className="fs-btn"
                onClick={() => handleOpenNewCustomStrategy(true)}
              >
                <IconCopy size={14} />
                Клонировать текущую в свою
              </button>
              <button
                type="button"
                className="fs-btn"
                disabled={syncingByeByeDPI || testingByeDPI}
                onClick={() => void handleSyncByeDPIWithByeByeDPI()}
                title="Загрузить актуальный список стратегий и рекомендуемых SNI из romanvht/ByeByeDPI на GitHub (только добавляет недостающие, не удаляя старые)"
                style={{
                  background: 'rgba(59, 130, 246, 0.12)',
                  borderColor: 'rgba(59, 130, 246, 0.38)',
                }}
              >
                <IconCloudDownload size={14} className={syncingByeByeDPI ? 'fs-spin' : undefined} />
                {syncingByeByeDPI ? 'Синхронизация...' : 'Синхронизировать с ByeByeDPI'}
              </button>
              {currentByeDPIPreset?.custom && (
                <>
                  <button
                    type="button"
                    className="fs-btn"
                    onClick={handleEditCurrentCustomStrategy}
                  >
                    <IconPencil size={14} />
                    Редактировать
                  </button>
                  <button
                    type="button"
                    className="fs-btn"
                    onClick={() => void handleDeleteCurrentCustomStrategy()}
                    style={{ color: '#ef4444', borderColor: 'rgba(239, 68, 68, 0.35)' }}
                  >
                    <IconTrash size={14} />
                    Удалить
                  </button>
                </>
              )}
            </div>

            {lastByeDPISyncNote && (
              <div
                style={{
                  fontSize: 11.5,
                  padding: '6px 10px',
                  borderRadius: 8,
                  background: 'rgba(59, 130, 246, 0.1)',
                  border: '1px solid rgba(59, 130, 246, 0.28)',
                  color: 'var(--text-2)',
                }}
              >
                {lastByeDPISyncNote}
              </div>
            )}

            {customEditorOpen && (
              <div
                style={{
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 8,
                  padding: '10px 12px',
                  borderRadius: 9,
                  background: 'var(--bg-2)',
                  border: '1px solid var(--accent)',
                }}
              >
                <div style={{ fontSize: 12, fontWeight: 700 }}>
                  {editingCustomId ? 'Редактирование пользовательской стратегии' : 'Новая пользовательская стратегия ByeDPI'}
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                  <input
                    type="text"
                    className="fs-text-input"
                    style={{ width: 220, fontFamily: 'inherit' }}
                    placeholder="Название стратегии"
                    value={customNameInput}
                    onChange={e => setCustomNameInput(e.target.value)}
                  />
                  <input
                    type="text"
                    className="fs-text-input"
                    style={{ flex: 1, minWidth: 260 }}
                    placeholder="-n {sni} -Qr -d1 -f-1 -r1+s -a1"
                    value={customArgsInput}
                    onChange={e => setCustomArgsInput(e.target.value)}
                  />
                </div>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
                  <span style={{ fontSize: 11, opacity: 0.7 }}>Быстрая вставка флагов:</span>
                  {['-n {sni}', '-Qr', '-f-1', '-d1+s', '-s1+s', '-r1+s', '-o1', '-t8', '-At,r,s', '-a1'].map(tok => (
                    <button
                      key={tok}
                      type="button"
                      className="fs-sni-pill"
                      onClick={() =>
                        setCustomArgsInput(prev => (prev.trim() ? `${prev.trim()} ${tok}` : tok))
                      }
                    >
                      + {tok}
                    </button>
                  ))}
                </div>
                <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
                  <button
                    type="button"
                    className="fs-btn"
                    onClick={() => setCustomEditorOpen(false)}
                  >
                    Отмена
                  </button>
                  <button
                    type="button"
                    className="fs-btn"
                    onClick={() => void handleSaveCustomStrategy()}
                    style={{ background: '#10b981', color: '#fff', borderColor: '#10b981' }}
                  >
                    <IconCheck size={14} />
                    Сохранить стратегию
                  </button>
                </div>
              </div>
            )}
          </div>

          {/* Тестирование стратегий ByeDPI */}
          <div
            className="fs-proxy-box"
            style={{
              flexDirection: 'column',
              alignItems: 'stretch',
              gap: 10,
            }}
          >
            <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
              <div>
                <div style={{ fontSize: 12.5, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <span>Тестирование стратегий ByeDPI (HTTP / TLS 1.2 / TLS 1.3 / Ping / Скорость)</span>
                  {bestByeDPISummary && (
                    <span
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: 4,
                        fontSize: 11,
                        fontWeight: 600,
                        padding: '2px 7px',
                        borderRadius: 6,
                        color: '#10b981',
                        background: 'rgba(16, 185, 129, 0.14)',
                        border: '1px solid rgba(16, 185, 129, 0.35)',
                      }}
                    >
                      <IconTrophy size={12} />
                      Лучшая: {byedpiNameById(bestByeDPISummary.strategy).split('·')[0].trim()} ({bestByeDPISummary.passedChecks}/{bestByeDPISummary.totalChecks} · {bestByeDPISummary.avgPingMs} мс
                      {(bestByeDPISummary.speedMbps ?? 0) > 0 ? ` · ↓ ${bestByeDPISummary.speedMbps!.toFixed(1)} Мбит/с` : ''}
                      {bestByeDPISummary.testedSni ? ` · SNI:${bestByeDPISummary.testedSni}` : ''})
                    </span>
                  )}
                </div>
                <div style={{ fontSize: 11.5, opacity: 0.75, marginTop: 2 }}>
                  Поднимает изолированный ciadpi.exe, проверяет цели Discord, YouTube, Google, Cloudflare и DNS через SOCKS5, а после теста автоматически замеряет скорость соединения у ТОП-{byedpiSpeedTopN} лучших результатов.
                </div>
              </div>

              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                {!testingByeDPI ? (
                  <>
                    <button
                      type="button"
                      className="fs-btn"
                      onClick={() => void handleTestCurrentByeDPI(false)}
                      disabled={!byedpiInfo?.found || updatingByeDPI}
                    >
                      <IconPlayerPlay size={14} />
                      Тест текущей
                    </button>
                    <button
                      type="button"
                      className="fs-btn"
                      onClick={() => void handleTestCurrentByeDPI(true)}
                      disabled={!byedpiInfo?.found || updatingByeDPI}
                      title="Прогнать текущую стратегию по всем отмеченным ниже SNI (даже если в стратегии нет {sni}, добавит -n {sni} -Qr) и выбрать лучший SNI"
                      style={{
                        background: 'rgba(59, 130, 246, 0.12)',
                        borderColor: 'rgba(59, 130, 246, 0.38)',
                      }}
                    >
                      <IconPlayerPlay size={14} />
                      Подобрать SNI ({byedpiTestSnis.length})
                    </button>
                    <button
                      type="button"
                      className="fs-btn"
                      onClick={() => void handleTestAllByeDPI()}
                      disabled={!byedpiInfo?.found || updatingByeDPI}
                      style={{
                        background: 'rgba(16, 185, 129, 0.14)',
                        borderColor: 'rgba(16, 185, 129, 0.45)',
                      }}
                    >
                      <IconPlayerPlay size={14} />
                      Протестировать все ({byedpiStrategiesList.length})
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    className="fs-btn"
                    onClick={() => void handleStopByeDPITests()}
                    style={{
                      background: 'rgba(239, 68, 68, 0.16)',
                      color: '#ef4444',
                      borderColor: 'rgba(239, 68, 68, 0.4)',
                    }}
                  >
                    <IconPlayerStop size={14} />
                    Остановить тест
                  </button>
                )}
              </div>
            </div>

            {/* Выбор N лучших стратегий для проверки скорости после теста ByeDPI */}
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                flexWrap: 'wrap',
                gap: 8,
                padding: '7px 10px',
                borderRadius: 8,
                background: 'var(--bg-2)',
                border: '1px solid var(--border)',
              }}
            >
              <span style={{ fontSize: 12, fontWeight: 600 }}>
                Проверка скорости соединения после теста у N лучших результатов:
              </span>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                {SPEED_TEST_TOP_N_PRESETS.map(presetN => {
                  const active = !byedpiCustomTopNOpen && byedpiSpeedTopN === presetN;
                  return (
                    <button
                      key={presetN}
                      type="button"
                      disabled={testingByeDPI}
                      className={`fs-sni-pill${active ? ' fs-sni-pill--active' : ''}`}
                      onClick={() => void handleSelectByeDPISpeedTopN(presetN, false)}
                      title={
                        presetN === 5
                          ? 'По умолчанию: проверять скорость у 5 лучших стратегий'
                          : `Проверять скорость у ${presetN} лучших стратегий`
                      }
                    >
                      ТОП-{presetN}
                      {presetN === 5 ? ' (по умолч.)' : ''}
                    </button>
                  );
                })}
                <button
                  type="button"
                  disabled={testingByeDPI}
                  className={`fs-sni-pill${isByeDPICustomTopN ? ' fs-sni-pill--active' : ''}`}
                  onClick={() => {
                    setByeDPICustomTopNOpen(true);
                    setByeDPICustomTopNInput(String(byedpiSpeedTopN));
                  }}
                  title="Указать своё количество лучших стратегий N (от 1 до 100)"
                >
                  Своё{!(SPEED_TEST_TOP_N_PRESETS as readonly number[]).includes(byedpiSpeedTopN) ? ` (${byedpiSpeedTopN})` : ''}
                </button>
                {isByeDPICustomTopN && (
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                    <input
                      type="number"
                      className="fs-port-input"
                      style={{ width: 64, padding: '2px 6px', fontSize: 11.5 }}
                      min={1}
                      max={100}
                      disabled={testingByeDPI}
                      value={byedpiCustomTopNInput || String(byedpiSpeedTopN)}
                      onChange={e => setByeDPICustomTopNInput(e.target.value)}
                      onKeyDown={e => {
                        if (e.key === 'Enter') {
                          const parsed = parseInt(byedpiCustomTopNInput, 10);
                          if (!Number.isNaN(parsed) && parsed >= 1) {
                            void handleSelectByeDPISpeedTopN(parsed, true);
                          }
                        }
                      }}
                    />
                    <button
                      type="button"
                      disabled={testingByeDPI}
                      className="fs-sni-pill fs-sni-pill--active"
                      onClick={() => {
                        const parsed = parseInt(byedpiCustomTopNInput || String(byedpiSpeedTopN), 10);
                        if (!Number.isNaN(parsed) && parsed >= 1) {
                          void handleSelectByeDPISpeedTopN(parsed, true);
                        }
                      }}
                    >
                      ОК
                    </button>
                  </div>
                )}
              </div>
            </div>

            {/* Настройка перебора разных SNI при тестировании */}
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 7,
                padding: '8px 10px',
                borderRadius: 8,
                background: 'var(--bg-2)',
                border: '1px solid var(--border)',
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
                <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontSize: 12, fontWeight: 600, cursor: 'pointer' }}>
                  <input
                    type="checkbox"
                    checked={byedpiTestMultiSni}
                    onChange={e => setByeDPITestMultiSni(e.target.checked)}
                    disabled={testingByeDPI}
                  />
                  <span>Перебирать разные SNI для стратегий с [SNI] ({byedpiTestSnis.length} из {byedpiSniPresets.length})</span>
                </label>
                <div style={{ display: 'flex', gap: 6 }}>
                  <button
                    type="button"
                    className="fs-sni-pill"
                    disabled={testingByeDPI}
                    onClick={() => {
                      setByeDPITestMultiSni(true);
                      setByeDPITestSnis([...byedpiSniPresets]);
                    }}
                  >
                    Выбрать все SNI
                  </button>
                  <button
                    type="button"
                    className="fs-sni-pill"
                    disabled={testingByeDPI}
                    onClick={() => setByeDPITestSnis([currentByeDPISni])}
                  >
                    Только текущий
                  </button>
                </div>
              </div>

              {byedpiTestMultiSni && (
                <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
                  {byedpiSniPresets.map(sniItem => {
                    const checked = byedpiTestSnis.includes(sniItem);
                    return (
                      <button
                        key={sniItem}
                        type="button"
                        disabled={testingByeDPI}
                        className={`fs-sni-pill${checked ? ' fs-sni-pill--active' : ''}`}
                        onClick={() => toggleByeDPITestSni(sniItem)}
                        title={checked ? `Убрать ${sniItem} из перебора теста` : `Включить ${sniItem} в перебор теста`}
                      >
                        {checked ? '✓ ' : '+ '}
                        {sniItem}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            {testingByeDPI && byedpiProgress && (
              <div
                style={{
                  fontSize: 12,
                  fontFamily: 'monospace',
                  padding: '7px 10px',
                  borderRadius: 8,
                  background: 'rgba(16, 185, 129, 0.12)',
                  border: '1px solid rgba(16, 185, 129, 0.3)',
                  color: '#10b981',
                }}
              >
                [{byedpiProgress.currentIndex}/{byedpiProgress.totalStrategies}] {byedpiProgress.phase}
              </div>
            )}

            {sortedByeDPISummaryIds.length > 0 && (
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                {sortedByeDPISummaryIds.map(id => {
                  const sm = byedpiSummaries[id];
                  if (!sm || sm.totalChecks <= 0) return null;
                  const isSelected = activeByeDPIReport?.strategy === id || (!activeByeDPIReport && id === currentByeDPIId);
                  const shortName = byedpiNameById(id).split('·')[0].trim();
                  return (
                    <button
                      key={id}
                      type="button"
                      className="fs-btn"
                      style={{
                        padding: '4px 8px',
                        fontSize: 11,
                        fontFamily: 'monospace',
                        borderColor: isSelected ? '#10b981' : undefined,
                        background: isSelected ? 'rgba(16, 185, 129, 0.14)' : undefined,
                      }}
                      onClick={() => {
                        if (byedpiReports[id]) {
                          setActiveByeDPIReport(byedpiReports[id]);
                        }
                        void handleSelectByeDPIStrategy(id, sm.testedSni);
                      }}
                      title={`Показать отчёт и выбрать стратегию ${byedpiNameById(id)}${sm.testedSni ? ` (лучший SNI: ${sm.testedSni})` : ''}`}
                    >
                      {sm.best ? '★ ' : ''}
                      {shortName}:{' '}
                      <span style={{ color: sm.successRate >= 80 ? '#10b981' : sm.successRate >= 50 ? '#f59e0b' : '#ef4444' }}>
                        {sm.passedChecks}/{sm.totalChecks}
                      </span>{' '}
                      · <span style={{ color: '#06b6d4' }}>{sm.avgPingMs} мс</span>
                      {(sm.speedMbps ?? 0) > 0 && (
                        <>
                          {' '}
                          · <span style={{ color: '#10b981', fontWeight: 700 }}>↓ {sm.speedMbps!.toFixed(1)} Мбит/с</span>
                        </>
                      )}
                      {sm.testedSni && (
                        <span style={{ color: '#a78bfa', marginLeft: 4 }}>[{sm.testedSni}]</span>
                      )}
                    </button>
                  );
                })}
              </div>
            )}

            {activeByeDPIReport && activeByeDPIReport.targets && activeByeDPIReport.targets.length > 0 && (
              <div
                style={{
                  borderRadius: 9,
                  padding: '10px 12px',
                  background: '#0f172a',
                  color: '#e2e8f0',
                  fontFamily: 'monospace',
                  fontSize: 11.5,
                  maxHeight: 270,
                  overflowY: 'auto',
                  border: '1px solid rgba(148, 163, 184, 0.25)',
                }}
              >
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    flexWrap: 'wrap',
                    gap: 8,
                    paddingBottom: 6,
                    marginBottom: 6,
                    borderBottom: '1px solid rgba(148, 163, 184, 0.2)',
                    color: '#94a3b8',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      onClick={() => handleStepByeDPIReport(-1)}
                      disabled={availableByeDPIReportIds.length <= 1}
                      title="Предыдущий отчёт теста ByeDPI"
                      aria-label="Предыдущий отчёт теста ByeDPI"
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        width: 24,
                        height: 22,
                        borderRadius: 5,
                        border: '1px solid rgba(148, 163, 184, 0.35)',
                        background: 'rgba(30, 41, 59, 0.9)',
                        color: availableByeDPIReportIds.length > 1 ? '#f8fafc' : '#475569',
                        cursor: availableByeDPIReportIds.length > 1 ? 'pointer' : 'default',
                        padding: 0,
                      }}
                    >
                      <IconChevronLeft size={14} />
                    </button>
                    <button
                      type="button"
                      onClick={() => handleStepByeDPIReport(1)}
                      disabled={availableByeDPIReportIds.length <= 1}
                      title="Следующий отчёт теста ByeDPI"
                      aria-label="Следующий отчёт теста ByeDPI"
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        width: 24,
                        height: 22,
                        borderRadius: 5,
                        border: '1px solid rgba(148, 163, 184, 0.35)',
                        background: 'rgba(30, 41, 59, 0.9)',
                        color: availableByeDPIReportIds.length > 1 ? '#f8fafc' : '#475569',
                        cursor: availableByeDPIReportIds.length > 1 ? 'pointer' : 'default',
                        padding: 0,
                      }}
                    >
                      <IconChevronRight size={14} />
                    </button>
                    {availableByeDPIReportIds.length > 0 && (
                      <span
                        style={{
                          fontSize: 10.5,
                          padding: '1px 6px',
                          borderRadius: 4,
                          background: 'rgba(16, 185, 129, 0.18)',
                          color: '#6ee7b7',
                          border: '1px solid rgba(16, 185, 129, 0.35)',
                        }}
                      >
                        {currentByeDPIReportIndex >= 0 ? currentByeDPIReportIndex + 1 : 1}/{availableByeDPIReportIds.length}
                      </span>
                    )}
                    <span style={{ fontWeight: 700, color: '#f8fafc' }}>
                      Отчёт: {byedpiNameById(activeByeDPIReport.strategy)}
                      {activeByeDPIReport.testedSni ? ` · SNI: ${activeByeDPIReport.testedSni}` : ''} (HTTP OK: {activeByeDPIReport.summary.httpOk}, ERR: {activeByeDPIReport.summary.httpErr}, UNSUP: {activeByeDPIReport.summary.httpUnsup})
                    </span>
                  </div>
                  <span style={{ color: '#38bdf8' }}>
                    Успешно: {activeByeDPIReport.summary.passedChecks}/{activeByeDPIReport.summary.totalChecks} ({activeByeDPIReport.summary.successRate}%) · Ср. пинг: {activeByeDPIReport.summary.avgPingMs} мс
                    {(activeByeDPIReport.summary.speedMbps ?? 0) > 0 ? ` · Скорость: ↓ ${activeByeDPIReport.summary.speedMbps!.toFixed(1)} Мбит/с` : ''}
                  </span>
                </div>

                {activeByeDPIReport.sniResults && activeByeDPIReport.sniResults.length > 1 && (
                  <div
                    style={{
                      display: 'flex',
                      flexWrap: 'wrap',
                      alignItems: 'center',
                      gap: 6,
                      paddingBottom: 6,
                      marginBottom: 6,
                      borderBottom: '1px solid rgba(148, 163, 184, 0.16)',
                    }}
                  >
                    <span style={{ color: '#94a3b8', fontSize: 10.5 }}>Результаты по SNI (клик — применить):</span>
                    {activeByeDPIReport.sniResults.map(sr => (
                      <button
                        key={sr.sni}
                        type="button"
                        onClick={() => void handleApplyByeDPISni(sr.sni)}
                        style={{
                          padding: '2px 7px',
                          borderRadius: 5,
                          fontSize: 10.5,
                          fontFamily: 'monospace',
                          fontWeight: 700,
                          cursor: 'pointer',
                          color: sr.best ? '#6ee7b7' : '#cbd5e1',
                          background: sr.best ? 'rgba(16, 185, 129, 0.2)' : 'rgba(30, 41, 59, 0.85)',
                          border: sr.best
                            ? '1px solid rgba(16, 185, 129, 0.5)'
                            : '1px solid rgba(148, 163, 184, 0.28)',
                        }}
                        title={`Применить ${sr.sni} как текущий Fake SNI`}
                      >
                        {sr.best ? '★ ' : ''}
                        {sr.sni}: {sr.passedChecks}/{sr.totalChecks} ({sr.avgPingMs} мс)
                      </button>
                    ))}
                  </div>
                )}

                <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                  {activeByeDPIReport.targets.map(t => (
                    <div
                      key={t.name}
                      style={{
                        display: 'grid',
                        gridTemplateColumns: 'minmax(150px, 1.3fr) minmax(230px, 2fr) 95px',
                        alignItems: 'center',
                        gap: 8,
                        padding: '2px 0',
                      }}
                    >
                      <span style={{ color: '#f1f5f9', fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        {t.name}
                      </span>

                      {t.isUrl ? (
                        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                          {[
                            { label: 'HTTP', val: t.httpStatus },
                            { label: 'TLS1.2', val: t.tls12 },
                            { label: 'TLS1.3', val: t.tls13 },
                          ].map(item => {
                            const st = tokenBadgeStyle(item.val);
                            return (
                              <span
                                key={item.label}
                                style={{
                                  padding: '1px 6px',
                                  borderRadius: 4,
                                  fontSize: 10.5,
                                  fontWeight: 700,
                                  color: st.color,
                                  background: st.bg,
                                  border: `1px solid ${st.border}`,
                                }}
                              >
                                {item.label}:{item.val || 'ERR'}
                              </span>
                            );
                          })}
                        </div>
                      ) : (
                        <span style={{ color: '#64748b', fontSize: 11 }}>ICMP / TCP DNS probe</span>
                      )}

                      <span
                        style={{
                          textAlign: 'right',
                          fontWeight: 700,
                          color: t.pingMs >= 0 ? '#22d3ee' : '#f59e0b',
                        }}
                      >
                        Ping: {t.pingText}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}