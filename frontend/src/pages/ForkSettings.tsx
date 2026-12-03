import { useState, useEffect, useCallback } from 'react';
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
  IconFolder,
} from '@tabler/icons-react';
import appIcon from '../assets/app-icon.png';
import { settingsStore } from '../lib/store';
import type { AppSettings, ZapretInfo } from '../lib/types';
import { CheckUpdate, GetVersion } from '../../wailsjs/go/backend/App';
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

type WailsAppExt = {
  GetStartMinimized?: () => Promise<boolean>;
  SetStartMinimized?: (v: boolean) => Promise<void>;
  OpenUpdateLog?: () => Promise<void>;
  GetZapretInfo?: () => Promise<ZapretInfo>;
  CheckZapretUpdate?: () => Promise<ZapretInfo>;
  UpdateZapret?: () => Promise<ZapretInfo>;
  InstallZapretVersion?: (targetVersion: string) => Promise<ZapretInfo>;
  SetZapretConfig?: (customDir: string, strategy: string) => Promise<ZapretInfo>;
  PickZapretDirDialog?: () => Promise<string>;
};

function getAppExt(): WailsAppExt | undefined {
  return (window as unknown as { go?: { backend?: { App?: WailsAppExt } } })?.go?.backend?.App;
}

export default function ForkSettings() {
  const [settings, setSettings] = useState<AppSettings>(() => settingsStore.get());
  const [version, setVersion] = useState('...');
  const [theme, setTheme] = useState<Theme>(() => themeStore.get());
  const [updatePause, setUpdatePause] = useState(() => getUpdatePauseState());
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [copiedMihomo, setCopiedMihomo] = useState(false);
  const [zapretInfo, setZapretInfo] = useState<ZapretInfo | null>(null);
  const [checkingZapretVer, setCheckingZapretVer] = useState(false);
  const [updatingZapret, setUpdatingZapret] = useState(false);

  const proxyEnabled = !!settings.proxyMode;
  const proxyPort = settings.proxyPort || 10808;
  const isUpdatePaused = updatePause.pausedNext || Boolean(updatePause.skippedVersion);

  const update = useCallback(<K extends keyof AppSettings>(key: K, value: AppSettings[K]) => {
    setSettings(s => {
      const next = { ...s, [key]: value };
      settingsStore.save(next);
      return next;
    });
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
      }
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
  }, []);

  useEffect(() => {
    const unsubSettings = settingsStore.subscribe(s => setSettings(s));
    const unsubTheme = themeStore.subscribe(t => setTheme(t));
    const onPauseChanged = () => setUpdatePause(getUpdatePauseState());
    window.addEventListener('mwpwdtt:update-pause-changed', onPauseChanged);

    GetVersion().then(setVersion).catch(() => {});
    void refreshZapret(true);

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
      window.removeEventListener('mwpwdtt:update-pause-changed', onPauseChanged);
    };
  }, [update, refreshZapret]);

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
          : 'Папка выбрана, но bin\\winws.exe или .bat стратегии не найдены',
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
      toastStore.show(`Стратегия Zapret: ${strat.replace(/\.bat$/i, '')}`, 2500);
    } catch {
      // ignore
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
    const recVer = zapretInfo?.recommendedVersion || '1.10.4';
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
      if (info.available) {
        window.dispatchEvent(
          new CustomEvent('mwpwdtt:show-update', {
            detail: { version: info.version, body: info.body, url: info.url },
          }),
        );
      } else {
        toastStore.show(`Установлена актуальная версия (v${version})`, 3500);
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

  const strategiesList =
    zapretInfo?.strategies && zapretInfo.strategies.length > 0
      ? zapretInfo.strategies
      : ['general (ALT).bat', 'general (ALT2).bat', 'general (ALT3).bat', 'general.bat'];

  const currentStrategy =
    settings.zapretStrategy || zapretInfo?.selected || 'general (ALT).bat';

  const zapretInstalled = zapretInfo?.installedVersion || '';
  const zapretRecommended = zapretInfo?.recommendedVersion || '1.10.4';
  const zapretLatest = zapretInfo?.latestVersion || '';
  const canUpdateZapret =
    Boolean(zapretInfo?.found) &&
    Boolean(zapretLatest) &&
    (Boolean(zapretInfo?.updateAvailable) ||
      !zapretInstalled ||
      zapretInstalled.toLowerCase() !== zapretLatest.toLowerCase());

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
            <span className="fs-subtitle">Оформление, внешний Zapret, трей, автоподключение, mihomo и обновления</span>
          </div>
        </div>
        <span className="fs-ver-pill">v{version}</span>
      </div>

      {/* Внешний Zapret (Discord / YouTube) */}
      <div className="fs-card">
        <div className="fs-card-head">
          <IconBolt size={16} />
          <span>Внешний Zapret (flowseal/zapret-discord-youtube)</span>
        </div>

        <div className="fs-row">
          <div className="fs-row-text">
            <span className="fs-row-label">
              Папка Zapret
              <span className="fs-badge">
                {zapretInfo?.found
                  ? `найден winws.exe · стратегий: ${zapretInfo.strategies.length}`
                  : 'ожидание папки'}
              </span>
            </span>
            <span className="fs-row-desc">
              По умолчанию ищется в папке с самой программой (или в подпапке zapret). Вы можете положить программу прямо в папку zapret либо указать кастомный путь ниже — winws.exe запускается скрыто без окон консоли.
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

        {zapretInfo?.found && (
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
                  {zapretInstalled || 'неизвестна'}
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
                      : `Откатить до v${zapretRecommended} (рек.)`}
                </button>
              </div>
            </div>
          </div>
        )}

        <div className="fs-row">
          <div className="fs-row-text">
            <span className="fs-row-label">Стратегия (.bat)</span>
            <span className="fs-row-desc">
              Выбранный батник разбирается автоматически, а при включённом «Прокси mihomo» трафик из 127.0.0.1:{proxyPort} также проходит через Zapret.
            </span>
          </div>
          <select
            className="fs-port-input"
            style={{ width: 220, fontFamily: 'inherit' }}
            value={currentStrategy}
            onChange={e => void handleSelectZapretStrategy(e.target.value)}
          >
            {strategiesList.map(st => (
              <option key={st} value={st}>
                {st}
              </option>
            ))}
          </select>
        </div>
      </div>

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
              Сразу подключаться к последнему выбранному серверу (включая Zapret или WDTT) с текущим режимом.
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
              Открывать программу сразу в системном трее без показа главного окна (удобно вместе с автозапуском и автоподключением).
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
              Чистый userspace-туннель без Wintun и системных маршрутов. Совместим и с серверами WDTT, и с режимом Zapret.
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
              Текущая версия: v{version}. Ручная проверка показывает доступный релиз даже при включённой паузе уведомлений.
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
    </div>
  );
}