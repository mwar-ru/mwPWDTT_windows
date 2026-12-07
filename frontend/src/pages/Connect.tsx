import { useState, useEffect, useRef, useCallback, useMemo } from 'react';
import type React from 'react';
import { useNavigate } from 'react-router-dom';
import {
  IconCloverFilled, IconPlus, IconChevronUp, IconPencil,
  IconFlameFilled, IconShieldFilled, IconLayoutGridFilled, IconCloudFilled, IconBrandSpeedtest,
  IconStarFilled, IconHeartFilled, IconBoltFilled, IconRocket,
  IconCrownFilled, IconDiamondFilled, IconLeafFilled, IconSnowflake,
  IconServer, IconGlobe, IconLockFilled, IconWifi, IconSettings2,
} from '@tabler/icons-react';
import AddServer from '../modals/Add-server';
import EditServer from '../modals/Edit-server';
import { serverStore, settingsStore } from '../lib/store';
import { tunnelStore } from '../lib/stores/tunnelStore';
import { themeStore } from '../lib/stores/themeStore';
import { toastStore } from '../lib/stores/toastStore';
import { logStore } from '../lib/stores/logStore';
import { wdttLinkStore } from '../lib/utils/wdttLink';
import { SaveProfile } from '../../wailsjs/go/backend/App';
import type {
  ByeDPIInfo,
  ByeDPIStrategyPreset,
  Server,
  TunnelState,
  ZapretInfo,
  ZapretStrategySummary,
} from '../lib/types';
import {
  BYEDPI_SERVER_ID,
  ZAPRET_SERVER_ID,
  formatByeDPIStrategyLabel,
  formatZapretStrategyLabel,
  hasAnyTestResults,
  resolveEffectiveSortMode,
  sortByeDPIStrategiesByMode,
  sortZapretStrategies,
  sortZapretStrategiesByMode,
} from '../lib/types';
import { Connect as WailsConnect, Disconnect as WailsDisconnect, ListProfiles } from '../../wailsjs/go/backend/App';
import shapeLight from '../assets/shape-light.png';
import shapeDark from '../assets/shape-dark.png';
import powerIcon from '../assets/power-icon.png';
import { splitTunnelApi } from '../lib/splitTunnelApi';
import { enterProxyMode, leaveProxyMode, onProxyReconnect } from '../lib/utils/proxyModeGuard';

import './Connect.css';

type WailsDPIExt = {
  GetZapretInfo?: () => Promise<ZapretInfo>;
  SetZapretConfig?: (customDir: string, strategy: string) => Promise<ZapretInfo>;
  GetZapretTestSummaries?: () => Promise<Record<string, ZapretStrategySummary>>;
  GetByeDPIInfo?: () => Promise<ByeDPIInfo>;
  SetByeDPIConfig?: (customDir: string, strategy: string, sni: string, systemProxy: boolean) => Promise<ByeDPIInfo>;
  GetByeDPITestSummaries?: () => Promise<Record<string, ZapretStrategySummary>>;
};

function getDPIExt(): WailsDPIExt | undefined {
  return (window as unknown as { go?: { backend?: { App?: WailsDPIExt } } })?.go?.backend?.App;
}

const DEFAULT_ZAPRET_STRATEGIES = sortZapretStrategies([
  'general.bat',
  'general (ALT).bat',
  'general (ALT2).bat',
  'general (ALT3).bat',
  'general (ALT4).bat',
  'general (ALT5).bat',
  'general (FAKE TLS AUTO).bat',
  'general (FAKE TLS AUTO ALT).bat',
  'general (MGTS).bat',
]);

const DEFAULT_BYEDPI_STRATEGIES: ByeDPIStrategyPreset[] = [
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

function makeZapretServer(strategy?: string): Server {
  const cleanStrat = (strategy || 'general (ALT).bat').replace(/\.bat$/i, '');
  return {
    id: ZAPRET_SERVER_ID,
    name: `Zapret · ${cleanStrat}`,
    host: 'zapret://local',
    password: '',
    icon: 'bolt',
    kind: 'zapret',
  };
}

function makeByeDPIServer(strategyName?: string): Server {
  const shortName = (strategyName || 'Win Default').split('·')[0].trim();
  return {
    id: BYEDPI_SERVER_ID,
    name: `ByeDPI · ${shortName}`,
    host: 'byedpi://local',
    password: '',
    icon: 'shield',
    kind: 'byedpi',
  };
}

const SERVER_ICONS: { key: string; render: (size: number) => React.ReactNode }[] = [
  { key: 'clover',     render: s => <IconCloverFilled size={s} /> },
  { key: 'flame',      render: s => <IconFlameFilled size={s} /> },
  { key: 'shield',     render: s => <IconShieldFilled size={s} /> },
  { key: 'grid',       render: s => <IconLayoutGridFilled size={s} /> },
  { key: 'cloud',      render: s => <IconCloudFilled size={s} /> },
  { key: 'speed',      render: s => <IconBrandSpeedtest size={s} stroke={2} /> },
  { key: 'star',       render: s => <IconStarFilled size={s} /> },
  { key: 'heart',      render: s => <IconHeartFilled size={s} /> },
  { key: 'bolt',       render: s => <IconBoltFilled size={s} /> },
  { key: 'rocket',     render: s => <IconRocket size={s} stroke={2} /> },
  { key: 'crown',      render: s => <IconCrownFilled size={s} /> },
  { key: 'diamond',    render: s => <IconDiamondFilled size={s} /> },
  { key: 'leaf',       render: s => <IconLeafFilled size={s} /> },
  { key: 'snowflake',  render: s => <IconSnowflake size={s} stroke={2} /> },
  { key: 'server',     render: s => <IconServer size={s} stroke={2} /> },
  { key: 'globe',      render: s => <IconGlobe size={s} stroke={2} /> },
  { key: 'lock',       render: s => <IconLockFilled size={s} /> },
  { key: 'wifi',       render: s => <IconWifi size={s} stroke={2} /> },
  { key: 'flag-ru',    render: s => <img src="/flags/ru.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-us',    render: s => <img src="/flags/us.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-de',    render: s => <img src="/flags/de.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-nl',    render: s => <img src="/flags/nl.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-fi',    render: s => <img src="/flags/fi.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-fr',    render: s => <img src="/flags/fr.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-gb',    render: s => <img src="/flags/gb.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-jp',    render: s => <img src="/flags/jp.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-pl',    render: s => <img src="/flags/pl.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-se',    render: s => <img src="/flags/se.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-ch',    render: s => <img src="/flags/ch.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-lt',    render: s => <img src="/flags/lt.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-lv',    render: s => <img src="/flags/lv.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-ee',    render: s => <img src="/flags/ee.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-cz',    render: s => <img src="/flags/cz.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-at',    render: s => <img src="/flags/at.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-ca',    render: s => <img src="/flags/ca.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-au',    render: s => <img src="/flags/au.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-sg',    render: s => <img src="/flags/sg.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-hk',    render: s => <img src="/flags/hk.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-tr',    render: s => <img src="/flags/tr.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
  { key: 'flag-kz',    render: s => <img src="/flags/kz.svg" alt="" width={s} height={s * 0.67} style={{ objectFit: 'cover', borderRadius: 2 }} /> },
];

function ServerIcon({ iconKey, size }: { iconKey?: string; size: number }) {
  const entry = SERVER_ICONS.find(i => i.key === (iconKey ?? 'clover')) ?? SERVER_ICONS[0];
  return <>{entry.render(size)}</>;
}

const PING_COLORS: Record<string, string> = {
  good: '#22c55e',
  mid: '#f59e0b',
  bad: '#ef4444',
  none: 'var(--border)',
};

function pingColor(ping?: number) {
  if (!ping) return PING_COLORS.none;
  if (ping < 100) return PING_COLORS.good;
  if (ping < 200) return PING_COLORS.mid;
  return PING_COLORS.bad;
}

const TUNNEL_LABEL: Record<TunnelState, string> = {
  idle: 'Подключить',
  connecting: 'Подключение...',
  connected: 'Отключить',
  disconnecting: 'Отключение...',
};

function PowerButton({ theme, tunnelState, isActive, isSpinning, linkFlash, selected, proxyMode, splitActive, onTunnel }: {
  theme: string; tunnelState: TunnelState; isActive: boolean; isSpinning: boolean;
  linkFlash: boolean; selected: Server | null; proxyMode: boolean; splitActive: boolean; onTunnel: () => void;
}) {
  const modeClass = proxyMode
    ? (isActive ? ' orb--proxy-active' : ' orb--proxy')
    : (splitActive && isActive ? ' orb--split-active' : '');
  return (
    <button
      type="button"
      className={`power-btn${proxyMode ? ' power-btn--proxy' : ''}`}
      onClick={onTunnel}
      disabled={!selected}
      title={selected ? TUNNEL_LABEL[tunnelState] : 'Добавьте сервер'}
      aria-label={selected ? TUNNEL_LABEL[tunnelState] : 'Добавьте сервер'}
    >
      <div className={`orb${isSpinning ? ' orb--spinning' : isActive ? ' orb--active' : ''}${linkFlash ? ' orb--flash' : ''}${modeClass}`}>
        <img src={theme === 'dark' ? shapeLight : shapeDark} alt="" draggable={false} />
      </div>
      <div className="power-icon">
        <img src={powerIcon} alt="" draggable={false} style={{ width: 28, height: 35 }} />
      </div>
    </button>
  );
}

function ServerSelector({
  servers, selected, listOpen, onToggleList, onSelect, onIconClick, onEdit,
  isZapret, zapretStrategies, zapretStrategy, zapretFound, zapretSummaries, onChangeZapretStrategy, onOpenZapretSettings,
  isByeDPI, byedpiStrategies, byedpiStrategy, byedpiFound, byedpiSni, byedpiSummaries, onChangeByeDPIStrategy, onOpenByeDPISettings,
}: {
  servers: Server[]; selected: Server | null; listOpen: boolean;
  onToggleList: () => void; onSelect: (s: Server) => void;
  onIconClick: (e: React.MouseEvent, s: Server) => void; onEdit: (s: Server) => void;
  isZapret: boolean; zapretStrategies: string[]; zapretStrategy: string; zapretFound: boolean;
  zapretSummaries: Record<string, ZapretStrategySummary>;
  onChangeZapretStrategy: (strat: string) => void; onOpenZapretSettings: () => void;
  isByeDPI: boolean; byedpiStrategies: ByeDPIStrategyPreset[]; byedpiStrategy: string; byedpiFound: boolean;
  byedpiSni: string; byedpiSummaries: Record<string, ZapretStrategySummary>;
  onChangeByeDPIStrategy: (stratId: string) => void; onOpenByeDPISettings: () => void;
}) {
  return (
    <div className="status-bar">
      {isZapret && !listOpen && (
        <div className="zapret-bar">
          <span className="zapret-bar-label" title={zapretFound ? 'winws2.exe / winws.exe найден' : 'Укажите папку zapret в настройках'}>
            <span className={`zapret-dot${zapretFound ? ' zapret-dot--ok' : ''}`} />
            Стратегия:
          </span>
          <select
            className="zapret-select"
            aria-label="Стратегия Zapret"
            value={zapretStrategy}
            onChange={e => onChangeZapretStrategy(e.target.value)}
          >
            {zapretStrategies.map(st => (
              <option key={st} value={st}>
                {formatZapretStrategyLabel(st, zapretSummaries, true)}
              </option>
            ))}
          </select>
          <button
            type="button"
            className="zapret-cfg-btn"
            onClick={onOpenZapretSettings}
            title="Настроить папку Zapret и протестировать стратегии"
            aria-label="Настроить папку Zapret"
          >
            <IconSettings2 size={15} stroke={2} />
          </button>
        </div>
      )}

      {isByeDPI && !listOpen && (
        <div className="zapret-bar">
          <span className="zapret-bar-label" title={byedpiFound ? 'ciadpi.exe найден' : 'Установите ciadpi.exe в настройках ByeDPI'}>
            <span className={`zapret-dot${byedpiFound ? ' zapret-dot--ok' : ''}`} />
            Стратегия:
          </span>
          <select
            className="zapret-select"
            aria-label="Стратегия ByeDPI"
            value={byedpiStrategy}
            onChange={e => onChangeByeDPIStrategy(e.target.value)}
          >
            {byedpiStrategies.map(st => (
              <option key={st.id} value={st.id}>
                {formatByeDPIStrategyLabel(st, byedpiSummaries)}
              </option>
            ))}
          </select>
          <span className="byedpi-sni-pill" title={`Текущий Fake SNI для {sni}: ${byedpiSni}`}>
            {byedpiSni}
          </span>
          <button
            type="button"
            className="zapret-cfg-btn"
            onClick={onOpenByeDPISettings}
            title="Настроить ByeDPI (ciadpi.exe), SNI, свои стратегии и тестирование"
            aria-label="Настроить ByeDPI"
          >
            <IconSettings2 size={15} stroke={2} />
          </button>
        </div>
      )}

      {listOpen && servers.length > 0 && (
        <div className="server-list">
          {servers.map(s => {
            const builtInZapret = s.id === ZAPRET_SERVER_ID || s.kind === 'zapret';
            const builtInByeDPI = s.id === BYEDPI_SERVER_ID || s.kind === 'byedpi';
            const builtInDPI = builtInZapret || builtInByeDPI;
            return (
              <div
                key={s.id}
                className={`server-item${s.id === selected?.id ? ' server-item--active' : ''}`}
                style={{ cursor: 'pointer' }}
                role="button"
                tabIndex={0}
                onClick={() => onSelect(s)}
                onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') onSelect(s); }}
              >
                <button
                  type="button"
                  className="server-icon-btn"
                  onClick={(e) => {
                    e.stopPropagation();
                    if (!builtInDPI) onIconClick(e, s);
                  }}
                  aria-label="Выбрать иконку"
                >
                  <ServerIcon iconKey={s.icon} size={20} />
                </button>
                <span className="status-name">
                  {s.name}
                </span>
                {builtInZapret && (
                  <span className="zapret-tag">DPI</span>
                )}
                {builtInByeDPI && (
                  <span className="zapret-tag zapret-tag--byedpi">BYEDPI</span>
                )}
                {s.ping != null && (
                  <span className="status-ping">
                    <span className="ping-dot" style={{ background: pingColor(s.ping) }} />
                    {s.ping}
                  </span>
                )}
                <button
                  type="button"
                  className="server-edit-btn"
                  onClick={(e) => {
                    e.stopPropagation();
                    if (builtInZapret) onOpenZapretSettings();
                    else if (builtInByeDPI) onOpenByeDPISettings();
                    else onEdit(s);
                  }}
                  aria-label={builtInZapret ? 'Настройки Zapret' : builtInByeDPI ? 'Настройки ByeDPI' : 'Редактировать'}
                >
                  {builtInDPI ? <IconSettings2 size={15} stroke={2} /> : <IconPencil size={15} stroke={2} />}
                </button>
              </div>
            );
          })}
        </div>
      )}

      <button type="button" className={`status-server${!selected ? ' status-server--empty' : ''}`} onClick={onToggleList}>
        <ServerIcon iconKey={selected?.icon} size={20} />
        <span className="status-name">{selected ? selected.name : 'Нет серверов'}</span>
        {isZapret && <span className="zapret-tag">DPI</span>}
        {isByeDPI && <span className="zapret-tag zapret-tag--byedpi">BYEDPI</span>}
        {selected?.ping != null && (
          <span className="status-ping">
            <span className="ping-dot" style={{ background: pingColor(selected.ping) }} />
            {selected.ping}
          </span>
        )}
        <IconChevronUp
          size={16}
          style={{ transform: listOpen ? 'rotate(0deg)' : 'rotate(180deg)', transition: 'transform 0.2s' }}
        />
      </button>
    </div>
  );
}

function IconPicker({ iconMenu, onPick, onClose }: {
  iconMenu: { server: Server; x: number; y: number };
  onPick: (key: string) => void; onClose: () => void;
}) {
  return (
    <>
      <button type="button" aria-label="Закрыть" className="icon-picker-backdrop" onClick={onClose} />
      <div
        className="icon-picker"
        style={{
          left: Math.min(iconMenu.x, window.innerWidth - 256),
          top: iconMenu.y - 4 - (Math.ceil(SERVER_ICONS.length / 6) * 40 + 20),
        }}
      >
        {SERVER_ICONS.map(ic => (
          <button
            type="button"
            key={ic.key}
            className={`icon-picker-btn${(iconMenu.server.icon ?? 'clover') === ic.key ? ' icon-picker-btn--active' : ''}`}
            onClick={() => onPick(ic.key)}
            title={ic.key}
          >
            {ic.render(18)}
          </button>
        ))}
      </div>
    </>
  );
}

export default function Connect() {
  const navigate = useNavigate();
  const [servers, setServers] = useState<Server[]>(() => serverStore.getAll());
  const [zapretStrategy, setZapretStrategy] = useState<string>(
    () => settingsStore.get().zapretStrategy || 'general (ALT).bat',
  );
  const [zapretStrategies, setZapretStrategies] = useState<string[]>(DEFAULT_ZAPRET_STRATEGIES);
  const [zapretFound, setZapretFound] = useState<boolean>(false);
  const [zapretSummaries, setZapretSummaries] = useState<Record<string, ZapretStrategySummary>>({});
  const [zapretSortRaw, setZapretSortRaw] = useState<string | undefined>(
    () => settingsStore.get().zapretStrategySort,
  );

  const [byedpiStrategy, setByeDPIStrategy] = useState<string>(
    () => settingsStore.get().byedpiStrategy || 'win_default',
  );
  const [byedpiStrategies, setByeDPIStrategies] = useState<ByeDPIStrategyPreset[]>(DEFAULT_BYEDPI_STRATEGIES);
  const [byedpiFound, setByeDPIFound] = useState<boolean>(false);
  const [byedpiSni, setByeDPISni] = useState<string>(
    () => settingsStore.get().byedpiSni || 'www.google.com',
  );
  const [byedpiSummaries, setByeDPISummaries] = useState<Record<string, ZapretStrategySummary>>({});
  const [byedpiSortRaw, setByeDPISortRaw] = useState<string | undefined>(
    () => settingsStore.get().byedpiStrategySort,
  );

  const sortedZapretStrategies = useMemo(() => {
    const mode = resolveEffectiveSortMode(zapretSortRaw, hasAnyTestResults(zapretSummaries));
    return sortZapretStrategiesByMode(zapretStrategies, mode, zapretSummaries);
  }, [zapretStrategies, zapretSortRaw, zapretSummaries]);

  const sortedByeDPIStrategies = useMemo(() => {
    const mode = resolveEffectiveSortMode(byedpiSortRaw, hasAnyTestResults(byedpiSummaries));
    return sortByeDPIStrategiesByMode(byedpiStrategies, mode, byedpiSummaries);
  }, [byedpiStrategies, byedpiSortRaw, byedpiSummaries]);

  const currentByeDPIPreset = useMemo(
    () => byedpiStrategies.find(st => st.id === byedpiStrategy) ?? byedpiStrategies[0],
    [byedpiStrategies, byedpiStrategy],
  );

  const zapretServer = useMemo(() => makeZapretServer(zapretStrategy), [zapretStrategy]);
  const byedpiServer = useMemo(() => makeByeDPIServer(currentByeDPIPreset?.name), [currentByeDPIPreset?.name]);
  const allServers = useMemo(() => [zapretServer, byedpiServer, ...servers], [zapretServer, byedpiServer, servers]);

  const [selectedId, setSelectedId] = useState<string>(() => {
    const lastId = serverStore.getLastSelectedId();
    const saved = serverStore.getAll();
    if (lastId === ZAPRET_SERVER_ID || lastId === BYEDPI_SERVER_ID) return lastId;
    if (lastId && saved.some(s => s.id === lastId)) return lastId;
    return ZAPRET_SERVER_ID;
  });

  const selected = useMemo(
    () => allServers.find(s => s.id === selectedId) ?? zapretServer,
    [allServers, selectedId, zapretServer],
  );
  const isZapret = selected.id === ZAPRET_SERVER_ID || selected.kind === 'zapret';
  const isByeDPI = selected.id === BYEDPI_SERVER_ID || selected.kind === 'byedpi';
  const isDPIBypass = isZapret || isByeDPI;

  const [listOpen, setListOpen] = useState(false);

  const refreshDPIInfo = useCallback(async () => {
    try {
      const ext = getDPIExt();
      if (ext?.GetZapretInfo) {
        const info = await ext.GetZapretInfo();
        setZapretFound(!!info.found);
        if (Array.isArray(info.strategies) && info.strategies.length > 0) {
          setZapretStrategies(info.strategies);
        }
        if (info.selected) {
          setZapretStrategy(info.selected);
        }
        if (info.strategySort) {
          setZapretSortRaw(info.strategySort);
        }
      }
      if (ext?.GetZapretTestSummaries) {
        const sumMap = await ext.GetZapretTestSummaries();
        if (sumMap) setZapretSummaries(sumMap);
      }
      if (ext?.GetByeDPIInfo) {
        const bInfo = await ext.GetByeDPIInfo();
        setByeDPIFound(!!bInfo.found);
        if (Array.isArray(bInfo.strategies) && bInfo.strategies.length > 0) {
          setByeDPIStrategies(bInfo.strategies);
        }
        if (bInfo.selected) {
          setByeDPIStrategy(bInfo.selected);
        }
        if (bInfo.sni) {
          setByeDPISni(bInfo.sni);
        }
        if (bInfo.strategySort) {
          setByeDPISortRaw(bInfo.strategySort);
        }
        const cur = settingsStore.get();
        const nextStrat = bInfo.selected || cur.byedpiStrategy;
        const nextSni = bInfo.sni || cur.byedpiSni;
        if (
          (nextStrat && nextStrat !== cur.byedpiStrategy) ||
          (nextSni && nextSni !== cur.byedpiSni)
        ) {
          settingsStore.save({
            ...cur,
            byedpiStrategy: nextStrat,
            byedpiSni: nextSni,
          });
        }
      }
      if (ext?.GetByeDPITestSummaries) {
        const bSumMap = await ext.GetByeDPITestSummaries();
        if (bSumMap) setByeDPISummaries(bSumMap);
      }
    } catch {
      // ignore outside Wails
    }
  }, []);

  useEffect(() => {
    void refreshDPIInfo();
    const onSumUpdated = () => { void refreshDPIInfo(); };
    window.addEventListener('mwpwdtt:zapret-summaries-updated', onSumUpdated);
    window.addEventListener('mwpwdtt:byedpi-summaries-updated', onSumUpdated);
    return () => {
      window.removeEventListener('mwpwdtt:zapret-summaries-updated', onSumUpdated);
      window.removeEventListener('mwpwdtt:byedpi-summaries-updated', onSumUpdated);
    };
  }, [refreshDPIInfo]);

  useEffect(() => {
    ListProfiles().then(profiles => {
      if (!profiles) return;
      const existing = serverStore.getAll();
      let changed = false;
      for (const [name, p] of Object.entries(profiles)) {
        const host = p.peer || '';
        if (!host) continue;
        const stored = existing.find(s => s.name === name || s.host === host);
        if (stored) {
          if (p.workers && stored.power !== p.workers) {
            serverStore.update({ ...stored, power: p.workers });
            changed = true;
          }
          continue;
        }
        const h4: [string,string,string,string] = [p.hashes?.[0]??'', p.hashes?.[1]??'', p.hashes?.[2]??'', p.hashes?.[3]??''];
        serverStore.add({ name, host, password: p.password ?? '', hashes: h4, power: p.workers });
        changed = true;
      }
      if (changed) {
        setServers(serverStore.getAll());
      }
    }).catch(() => {});
  }, []);

  const [tunnelState, setTunnelState] = useState<TunnelState>(() => tunnelStore.get());
  useEffect(() => tunnelStore.subscribe(setTunnelState), []);
  const [theme, setTheme] = useState(() => themeStore.getResolved());
  useEffect(() => themeStore.subscribe(() => setTheme(themeStore.getResolved())), []);

  const selectedRef = useRef(selected);
  const tunnelStateRef = useRef(tunnelState);

  useEffect(() => {
    selectedRef.current = selected;
    tunnelStateRef.current = tunnelState;
  });

  useEffect(() => {
    serverStore.setLastSelectedId(selected?.id ?? ZAPRET_SERVER_ID);
  }, [selected?.id]);

  const [addServerOpen, setAddServerOpen] = useState(false);
  const [editServer, setEditServer] = useState<Server | null>(null);

  const [linkFlash, setLinkFlash] = useState(false);
  const linkFlashTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => { if (linkFlashTimerRef.current) clearTimeout(linkFlashTimerRef.current); };
  }, []);

  useEffect(() => {
    return wdttLinkStore.subscribe((link) => {
      if (!link) return;
      const consumed = wdttLinkStore.consume();
      if (!consumed) return;

      const applyLink = async () => {
        const h4 = consumed.hashes.slice(0, 4);
        const padded: [string,string,string,string] = [h4[0]??'', h4[1]??'', h4[2]??'', h4[3]??''];

        const existingNames = serverStore.getAll().map(s => s.name);
        let autoName = consumed.name || 'Сервер';
        if (autoName === 'Server') autoName = 'Сервер';
        let counter = 1;
        while (existingNames.includes(`${autoName} ${counter}`)) counter++;
        const name = `${autoName} ${counter}`;

        await SaveProfile(name, {
          peer: consumed.host,
          password: consumed.password,
          hashes: h4 as unknown as string[],
          workers: consumed.workers,
          turn: '', port: consumed.port || '', device_id: '', listen: '', turn_tcp: false,
        });
        const s = serverStore.add({
          name,
          host: consumed.host,
          password: consumed.password,
          hashes: padded,
          power: consumed.workers,
        });
        setServers(serverStore.getAll());
        setSelectedId(s.id);
        setLinkFlash(true);
        if (linkFlashTimerRef.current) clearTimeout(linkFlashTimerRef.current);
        linkFlashTimerRef.current = setTimeout(() => setLinkFlash(false), 800);
        toastStore.show(`Профиль добавлен: ${name}`, 3000);
      };
      applyLink().catch(e => {
        console.warn('applyLink failed:', e);
        toastStore.show('Не удалось добавить сервер по ссылке', 3000);
      });
    });
  }, []);

  const connectingRef = useRef(false);

  const doConnect = async () => {
    const cur = selectedRef.current;
    if (!cur) return;
    if (tunnelStore.get() !== 'idle') return;
    if (connectingRef.current) return;
    connectingRef.current = true;

    const s = settingsStore.get();
    const curIsZapret = cur.id === ZAPRET_SERVER_ID || cur.kind === 'zapret';
    const curIsByeDPI = cur.id === BYEDPI_SERVER_ID || cur.kind === 'byedpi';

    if (curIsZapret) {
      tunnelStore.set('connecting');
      logStore.clear();
      try {
        await WailsConnect({
          mode: 'zapret',
          zapretDir: s.zapretDir || '',
          zapretStrategy: s.zapretStrategy || zapretStrategy,
          proxyMode: !!s.proxyMode,
          proxyPort: s.proxyPort || 10808,
        } as never);
      } catch (e: unknown) {
        const msg = e instanceof Error ? e.message : String(e);
        logStore.push('ERROR', msg);
        toastStore.show(msg, 6000);
        tunnelStore.set('idle');
      } finally {
        connectingRef.current = false;
      }
      return;
    }

    if (curIsByeDPI) {
      tunnelStore.set('connecting');
      logStore.clear();
      try {
        const sysProxy = s.byedpiSystemProxy !== false;
        await WailsConnect({
          mode: 'byedpi',
          byedpiDir: s.byedpiDir || '',
          byedpiStrategy: s.byedpiStrategy || byedpiStrategy,
          byedpiSni: s.byedpiSni || byedpiSni,
          byedpiSystemProxy: sysProxy,
          proxyMode: !!s.proxyMode,
          proxyPort: s.proxyPort || 10808,
        } as never);
      } catch (e: unknown) {
        const msg = e instanceof Error ? e.message : String(e);
        logStore.push('ERROR', msg);
        toastStore.show(msg, 6000);
        tunnelStore.set('idle');
      } finally {
        connectingRef.current = false;
      }
      return;
    }

    const hashes = (cur.hashes ?? []).filter(h => h.trim());
    if (hashes.length === 0) {
      toastStore.show('Добавьте хеши в профиле сервера');
      connectingRef.current = false;
      return;
    }
    tunnelStore.set('connecting');
    logStore.clear();
    try {
      const workers = cur.power || Math.max(9, hashes.length * 9);
      await WailsConnect({
        mode: 'wdtt',
        peerAddr: cur.host,
        password: cur.password,
        hashes,
        deviceId: cur.deviceId,
        workers,
        captchaMode: 'auto',
        obfsMode: s.obfsMode || 'audio',
        turnTcp: s.turnTcp || false,
        proxyMode: !!s.proxyMode,
        proxyPort: s.proxyPort || 10808,
      } as never);
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      logStore.push('ERROR', msg);
      toastStore.show(msg, 6000);
      tunnelStore.set('idle');
    } finally {
      connectingRef.current = false;
    }
  };

  const reconnectAtRef = useRef(0);

  const handleTunnel = async () => {
    const cur = selectedRef.current;
    if (!cur) return;
    const curIsDPI =
      cur.id === ZAPRET_SERVER_ID || cur.kind === 'zapret' ||
      cur.id === BYEDPI_SERVER_ID || cur.kind === 'byedpi';
    if (tunnelState === 'idle') {
      if (!curIsDPI && Date.now() < reconnectAtRef.current) {
        const secs = Math.ceil((reconnectAtRef.current - Date.now()) / 1000);
        toastStore.show(`Подождите ${secs} сек.`, 2000);
        return;
      }
      if (!curIsDPI) {
        toastStore.show('Убедитесь что другие VPN отключены', 4000);
      }
      await doConnect();
    } else if (tunnelState === 'connected' || tunnelState === 'connecting') {
      tunnelStore.set('disconnecting');
      try {
        await WailsDisconnect();
      } catch {
        // ignore
      } finally {
        tunnelStore.set('idle');
        if (!curIsDPI) {
          reconnectAtRef.current = Date.now() + 4000;
        }
      }
    }
  };

  const handleSelectServer = async (s: Server) => {
    const prevId = selected?.id;
    setSelectedId(s.id);
    setListOpen(false);
    if (prevId !== s.id && (tunnelStore.get() === 'connected' || tunnelStore.get() === 'connecting')) {
      tunnelStore.set('disconnecting');
      try {
        await WailsDisconnect();
      } catch {
        // ignore
      } finally {
        tunnelStore.set('idle');
        toastStore.show(`Предыдущее подключение остановлено. Выбран: ${s.name}`, 3000);
      }
    }
  };

  const handleChangeZapretStrategy = async (nextStrat: string) => {
    setZapretStrategy(nextStrat);
    const curSettings = settingsStore.get();
    settingsStore.save({ ...curSettings, zapretStrategy: nextStrat });
    const isActive = isZapret && (tunnelStore.get() === 'connected' || tunnelStore.get() === 'connecting');
    try {
      await getDPIExt()?.SetZapretConfig?.(curSettings.zapretDir || '', nextStrat);
      if (isActive) {
        toastStore.show(`Zapret перезапущен со стратегией ${nextStrat.replace(/\.bat$/i, '')}`, 2800);
      }
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка переключения стратегии Zapret: ${msg}`, 4500);
    }
  };

  const handleChangeByeDPIStrategy = async (nextStratId: string) => {
    setByeDPIStrategy(nextStratId);
    const curSettings = settingsStore.get();
    // Preserve the user's currently selected Fake SNI instead of overwriting it with historical testedSni.
    const nextSni = byedpiSni || curSettings.byedpiSni || 'www.google.com';
    settingsStore.save({ ...curSettings, byedpiStrategy: nextStratId, byedpiSni: nextSni });
    const isActive = isByeDPI && (tunnelStore.get() === 'connected' || tunnelStore.get() === 'connecting');
    const presetName = byedpiStrategies.find(st => st.id === nextStratId)?.name || nextStratId;
    try {
      await getDPIExt()?.SetByeDPIConfig?.(
        curSettings.byedpiDir || '',
        nextStratId,
        nextSni,
        curSettings.byedpiSystemProxy !== false,
      );
      if (isActive) {
        toastStore.show(`ByeDPI перезапущен: ${presetName} (SNI: ${nextSni})`, 2800);
      }
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      toastStore.show(`Ошибка переключения стратегии ByeDPI: ${msg}`, 4500);
    }
  };

  const handleAdd = (data: Omit<Server, 'id'>) => {
    const s = serverStore.add(data);
    setServers(serverStore.getAll());
    setSelectedId(s.id);
  };

  const handleSave = (server: Server) => {
    serverStore.update(server);
    const all = serverStore.getAll();
    setServers(all);
  };

  const handleDelete = (id: string) => {
    serverStore.remove(id);
    const all = serverStore.getAll();
    setServers(all);
    if (selectedId === id) setSelectedId(all[0]?.id ?? ZAPRET_SERVER_ID);
  };

  const [iconMenu, setIconMenu] = useState<{ server: Server; x: number; y: number } | null>(null);

  const handleIconClick = (e: React.MouseEvent, server: Server) => {
    e.stopPropagation();
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    setIconMenu({ server, x: rect.left, y: rect.top });
  };

  const handlePickIcon = (key: string) => {
    if (!iconMenu) return;
    const updated = { ...iconMenu.server, icon: key };
    serverStore.update(updated);
    const all = serverStore.getAll();
    setServers(all);
    setIconMenu(null);
  };

  const [proxyMode, setProxyMode] = useState<boolean>(() => !!settingsStore.get().proxyMode);
  const [proxyPort, setProxyPort] = useState<number>(() => settingsStore.get().proxyPort || 10808);
  const [splitSupported, setSplitSupported] = useState<boolean>(false);
  const [splitEnabled, setSplitEnabled] = useState<boolean>(false);
  const [modeBusy, setModeBusy] = useState<boolean>(false);
  const pendingReconnectRef = useRef<boolean>(false);
  const doConnectRef = useRef<() => Promise<void>>(doConnect);
  doConnectRef.current = doConnect;

  const refreshSplitState = useCallback(async () => {
    try {
      const supported = await splitTunnelApi.isSupported();
      setSplitSupported(supported);
      if (supported) {
        const cfg = await splitTunnelApi.getConfig();
        setSplitEnabled(!!cfg.enabled && cfg.mode !== 'global');
      }
    } catch {
      setSplitSupported(false);
    }
  }, []);

  useEffect(() => {
    void refreshSplitState();
    const unsubSettings = settingsStore.subscribe(s => {
      setProxyMode(!!s.proxyMode);
      setProxyPort(s.proxyPort || 10808);
      if (s.zapretStrategy) setZapretStrategy(s.zapretStrategy);
      if (s.zapretStrategySort !== undefined) setZapretSortRaw(s.zapretStrategySort);
      if (s.byedpiStrategy) setByeDPIStrategy(s.byedpiStrategy);
      if (s.byedpiStrategySort !== undefined) setByeDPISortRaw(s.byedpiStrategySort);
      if (s.byedpiSni) setByeDPISni(s.byedpiSni);
      void refreshSplitState();
      void refreshDPIInfo();
    });
    const unsubReconnect = onProxyReconnect(() => {
      const curState = tunnelStore.get();
      if (curState === 'connected' || curState === 'connecting') {
        pendingReconnectRef.current = true;
        tunnelStore.set('disconnecting');
        void WailsDisconnect().catch(() => {}).finally(() => {
          tunnelStore.set('idle');
        });
      }
    });
    const onSplitChanged = () => { void refreshSplitState(); };
    window.addEventListener('mwpwdtt:split-changed', onSplitChanged);
    return () => {
      unsubSettings();
      unsubReconnect();
      window.removeEventListener('mwpwdtt:split-changed', onSplitChanged);
    };
  }, [refreshSplitState, refreshDPIInfo]);

  useEffect(() => {
    if (tunnelState !== 'idle' || !pendingReconnectRef.current) return;
    pendingReconnectRef.current = false;
    const timer = setTimeout(() => {
      if (tunnelStore.get() === 'idle' && selectedRef.current) {
        void doConnectRef.current();
      }
    }, 400);
    return () => clearTimeout(timer);
  }, [tunnelState]);

  const handleToggleProxyMode = async (next: boolean) => {
    if (modeBusy) return;
    setModeBusy(true);
    try {
      const curSettings = settingsStore.get();
      const port = curSettings.proxyPort || 10808;
      settingsStore.save({ ...curSettings, proxyMode: next, proxyPort: port });
      setProxyMode(next);
      setProxyPort(port);

      const wasActive = tunnelStore.get() === 'connected' || tunnelStore.get() === 'connecting';

      if (next) {
        const guarded = await enterProxyMode(splitTunnelApi, port);
        await refreshSplitState();
        window.dispatchEvent(new Event('mwpwdtt:split-changed'));
        if (wasActive) {
          pendingReconnectRef.current = true;
          tunnelStore.set('disconnecting');
          toastStore.show(`Режим SOCKS5 (127.0.0.1:${port}) — переподключение...`, 3500);
          try {
            await WailsDisconnect();
          } finally {
            tunnelStore.set('idle');
          }
        } else {
          toastStore.show(
            guarded
              ? `Режим SOCKS5 (127.0.0.1:${port}) — Split Tunneling скрыто приостановлен`
              : `Режим SOCKS5 (127.0.0.1:${port}) включён`,
            3000,
          );
        }
      } else {
        const restored = await leaveProxyMode(splitTunnelApi);
        await refreshSplitState();
        window.dispatchEvent(new Event('mwpwdtt:split-changed'));
        if (wasActive) {
          pendingReconnectRef.current = true;
          tunnelStore.set('disconnecting');
          toastStore.show(
            restored
              ? 'Обычный режим (Split Tunneling восстановлен) — переподключение...'
              : 'Обычный режим — переподключение...',
            3500,
          );
          try {
            await WailsDisconnect();
          } finally {
            tunnelStore.set('idle');
          }
        } else {
          toastStore.show(
            restored
              ? 'Обычный режим — прежние настройки Split Tunneling восстановлены'
              : 'Обычный режим',
            3000,
          );
        }
      }
    } finally {
      setModeBusy(false);
    }
  };

  const handleToggleSplitTunnel = async (next: boolean) => {
    if (modeBusy || proxyMode || !splitSupported) return;
    setModeBusy(true);
    try {
      const cfg = await splitTunnelApi.getConfig();
      const nextMode = next && cfg.mode === 'global' ? 'include' : cfg.mode;
      const saved = await splitTunnelApi.saveConfig({ ...cfg, enabled: next, mode: nextMode });
      setSplitEnabled(!!saved.enabled && saved.mode !== 'global');
      window.dispatchEvent(new Event('mwpwdtt:split-changed'));
      toastStore.show(
        next ? 'Split Tunneling включён' : 'Split Tunneling выключен',
        2500,
      );
    } catch (e) {
      toastStore.show(`Ошибка Split Tunneling: ${String(e)}`, 4000);
    } finally {
      setModeBusy(false);
    }
  };

  const isActive = tunnelState === 'connected';
  const isSpinning = tunnelState === 'connecting';
  const splitActive = splitSupported && splitEnabled && !proxyMode && !isDPIBypass;

  return (
    <>
      <main className={`main${proxyMode ? ' main--proxy' : ''}`}>
        <div className="quick-modes">
          <label className={`mode-check${proxyMode ? ' mode-check--proxy' : ''}`}>
            <input
              type="checkbox"
              checked={proxyMode}
              disabled={modeBusy}
              onChange={e => void handleToggleProxyMode(e.target.checked)}
            />
            <span>Прокси mihomo</span>
            {proxyMode && <span className="mode-check-port">:{proxyPort}</span>}
          </label>

          {splitSupported && !isDPIBypass && (
            <label
              className={`mode-check${splitActive ? ' mode-check--split' : ''}${proxyMode ? ' mode-check--paused' : ''}`}
              title={proxyMode ? 'Приостановлено на время работы режима прокси для mihomo' : 'Маршрутизация отдельных приложений (Split Tunneling)'}
            >
              <input
                type="checkbox"
                checked={splitActive}
                disabled={modeBusy || proxyMode}
                onChange={e => void handleToggleSplitTunnel(e.target.checked)}
              />
              <span>{proxyMode ? 'Split Tunnel (пауза)' : 'Split Tunnel'}</span>
            </label>
          )}
        </div>

        <button type="button" className="btn-add" onClick={() => setAddServerOpen(true)} aria-label="Добавить сервер">
          <IconPlus stroke={2} size={22} />
        </button>

        <PowerButton
          theme={theme}
          tunnelState={tunnelState}
          isActive={isActive}
          isSpinning={isSpinning}
          linkFlash={linkFlash}
          selected={selected}
          proxyMode={proxyMode}
          splitActive={splitActive}
          onTunnel={handleTunnel}
        />

        <div className="tunnel-status-wrap">
          <span className={`tunnel-label-text${proxyMode && isActive ? ' tunnel-label-text--proxy' : splitActive && isActive ? ' tunnel-label-text--split' : ''}`}>
            {selected ? TUNNEL_LABEL[tunnelState] : 'Нет серверов'}
          </span>
          {proxyMode && (
            <span className={`mode-indicator mode-indicator--proxy${isActive ? ' mode-indicator--live' : ''}`}>
              <span className="mode-dot" />
              SOCKS5 · 127.0.0.1:{proxyPort} · {isActive ? (isZapret ? 'ZAPRET' : isByeDPI ? 'BYEDPI' : 'VPN') : 'DIRECT'}
            </span>
          )}
          {!proxyMode && isZapret && (
            <span className={`mode-indicator mode-indicator--zapret${isActive ? ' mode-indicator--live' : ''}`}>
              <span className="mode-dot" />
              Zapret DPI · {zapretStrategy.replace(/\.bat$/i, '')}
            </span>
          )}
          {!proxyMode && isByeDPI && (
            <span className={`mode-indicator mode-indicator--byedpi${isActive ? ' mode-indicator--live' : ''}`}>
              <span className="mode-dot" />
              ByeDPI · {(currentByeDPIPreset?.name || byedpiStrategy).split('·')[0].trim()} · SNI: {byedpiSni}
            </span>
          )}
          {!proxyMode && !isDPIBypass && splitActive && (
            <span className={`mode-indicator mode-indicator--split${isActive ? ' mode-indicator--live' : ''}`}>
              <span className="mode-dot" />
              Split Tunneling
            </span>
          )}
        </div>

        <ServerSelector
          servers={allServers}
          selected={selected}
          listOpen={listOpen}
          onToggleList={() => setListOpen(o => !o)}
          onSelect={s => void handleSelectServer(s)}
          onIconClick={handleIconClick}
          onEdit={(s) => setEditServer(s)}
          isZapret={isZapret}
          zapretStrategies={sortedZapretStrategies}
          zapretStrategy={zapretStrategy}
          zapretFound={zapretFound}
          zapretSummaries={zapretSummaries}
          onChangeZapretStrategy={st => void handleChangeZapretStrategy(st)}
          onOpenZapretSettings={() => navigate('/mw-settings?tab=zapret')}
          isByeDPI={isByeDPI}
          byedpiStrategies={sortedByeDPIStrategies}
          byedpiStrategy={byedpiStrategy}
          byedpiFound={byedpiFound}
          byedpiSni={byedpiSni}
          byedpiSummaries={byedpiSummaries}
          onChangeByeDPIStrategy={st => void handleChangeByeDPIStrategy(st)}
          onOpenByeDPISettings={() => navigate('/mw-settings?tab=byedpi')}
        />

        {addServerOpen && <AddServer onClose={() => setAddServerOpen(false)} onAdd={handleAdd} />}
        {editServer && (
          <EditServer
            server={editServer}
            onClose={() => setEditServer(null)}
            onSave={handleSave}
            onDelete={handleDelete}
          />
        )}

        {iconMenu && (
          <IconPicker
            iconMenu={iconMenu}
            onPick={handlePickIcon}
            onClose={() => setIconMenu(null)}
          />
        )}
      </main>
    </>
  );
}