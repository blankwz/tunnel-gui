import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  AppConfig,
  BinaryStatus,
  DEFAULT_CONFIG,
  DownloadProgress,
  ErrorHint,
  getProviderMeta,
  LocalNode,
  LocalTargetStatus,
  LogEntry,
  TunnelProfile,
  TunnelProvider,
  TunnelStatus,
} from './types';
import { backend } from './wailsBridge';
import TopologyCanvas from './components/TopologyCanvas';
import PortCentricView from './components/PortCentricView';
import RouteListView from './components/RouteListView';
import GuideModal from './components/GuideModal';
import EngineDrawer from './components/EngineDrawer';
import AdvancedDrawer from './components/AdvancedDrawer';
import CFZeroTrustTutorialModal from './components/CFZeroTrustTutorialModal';
import VPSModal from './VPSModal';

const MAX_UI_LOGS = 500;

export default function App() {
  const [config, setConfig] = useState<AppConfig>(DEFAULT_CONFIG);
  const [status, setStatus] = useState<TunnelStatus>({
    state: 'stopped',
    provider: 'cf-quick',
    publicUrl: '',
    startedAt: 0,
    error: '',
    errorHint: null,
    tunnels: {},
    nodes: {},
  });
  const [binStatus, setBinStatus] = useState<BinaryStatus | null>(null);
  const [downloading, setDownloading] = useState(false);
  const [dlProgress, setDlProgress] = useState<DownloadProgress | null>(null);
  const [localProbes, setLocalProbes] = useState<Record<string, LocalTargetStatus>>({});
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [actionError, setActionError] = useState('');
  const [now, setNow] = useState(() => Date.now());

  // Modals / Drawers
  const [guideOpen, setGuideOpen] = useState(false);
  const [guideMode, setGuideMode] = useState<'edit' | 'add'>('edit');
  const [guideTargetTunnelId, setGuideTargetTunnelId] = useState<string>('tun-1');
  const [editingTunnelId, setEditingTunnelId] = useState<string | null>(null);
  const [advOpen, setAdvOpen] = useState(false);
  const [advTab, setAdvTab] = useState<'settings' | 'logs'>('settings');
  const [vpsModalOpen, setVpsModalOpen] = useState(false);
  const [ztTutorialOpen, setZtTutorialOpen] = useState(false);
  const [ztTutorialTunnelId, setZtTutorialTunnelId] = useState<string>('tun-1');

  const probeAllNodes = useCallback((nodes: LocalNode[]) => {
    if (!nodes.length) return;
    backend
      .checkAllLocalTargets(nodes)
      .then((res) => setLocalProbes(res))
      .catch(() => {});
  }, []);

  const probeSingleNode = useCallback((node: LocalNode) => {
    if (!node.port || node.port < 1 || node.port > 65535) return;
    backend
      .checkLocalTarget(node.host || '127.0.0.1', node.port)
      .then((res) => setLocalProbes((prev) => ({ ...prev, [node.id]: res })))
      .catch(() => {});
  }, []);

  useEffect(() => {
    let mounted = true;
    (async () => {
      try {
        const [cfg, st, bin, initialLogs] = await Promise.all([
          backend.getConfig(),
          backend.getTunnelStatus(),
          backend.getCFBinaryStatus(),
          backend.getLogs(),
        ]);
        if (!mounted) return;
        setConfig(cfg);
        setStatus(st);
        setBinStatus(bin);
        setLogs((initialLogs ?? []).slice(-MAX_UI_LOGS));
        probeAllNodes(cfg.nodes);
        if (!cfg.hasGuided) {
          setGuideMode('edit');
          setGuideTargetTunnelId(cfg.tunnels[0]?.id || 'tun-1');
          setGuideOpen(true);
        }
      } catch (err) {
        if (mounted) setActionError(String(err));
      }
    })();

    const offStatus = backend.onEvent<TunnelStatus>('tunnel:status', (st) => {
      setStatus(st);
    });
    const offLog = backend.onEvent<LogEntry>('tunnel:log', (entry) => {
      setLogs((prev) => [...prev.slice(-(MAX_UI_LOGS - 1)), entry]);
    });
    const offProgress = backend.onEvent<DownloadProgress>('downloader:progress', (p) => {
      setDlProgress(p);
    });
    const offConfig = backend.onEvent<AppConfig>('config:updated', (nextCfg) => {
      setConfig(nextCfg);
    });

    return () => {
      mounted = false;
      offStatus();
      offLog();
      offProgress();
      offConfig();
    };
  }, [probeAllNodes]);

  useEffect(() => {
    if (status.state !== 'running' && status.state !== 'starting') return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [status.state]);

  // Background lightweight health patrol (every 30s while running) to catch crashed local services before users hit 502
  const nodesRef = useRef<LocalNode[]>(config.nodes);
  nodesRef.current = config.nodes;
  useEffect(() => {
    if (status.state !== 'running') return;
    const patrol = setInterval(() => {
      probeAllNodes(nodesRef.current);
    }, 30000);
    return () => clearInterval(patrol);
  }, [status.state, probeAllNodes]);

  // Debounced config persistence (300ms) to avoid concurrent disk write races during rapid typing
  const saveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => {
    return () => {
      if (saveTimerRef.current) clearTimeout(saveTimerRef.current);
    };
  }, []);

  const persistConfig = useCallback((next: AppConfig) => {
    setConfig(next);
    if (saveTimerRef.current) {
      clearTimeout(saveTimerRef.current);
    }
    saveTimerRef.current = setTimeout(() => {
      backend.saveConfig(next).catch(() => {});
    }, 300);
  }, []);

  const handleUpdateTunnel = (tunnelId: string, patch: Partial<TunnelProfile>) => {
    const nextTunnels = config.tunnels.map((t) => (t.id === tunnelId ? { ...t, ...patch } : t));
    const primary = nextTunnels[0];
    persistConfig({
      ...config,
      tunnels: nextTunnels,
      provider: primary?.provider ?? config.provider,
      serverAddr: primary?.serverAddr ?? config.serverAddr,
      serverPort: primary?.serverPort ?? config.serverPort,
      baseDomain: primary?.baseDomain ?? config.baseDomain,
      token: primary?.token ?? config.token,
      protocol: primary?.protocol ?? config.protocol,
      cfToken: primary?.cfToken ?? config.cfToken,
      cfProtocol: primary?.cfProtocol ?? config.cfProtocol,
    });
  };

  const handleRemoveTunnel = async (tunnelId: string) => {
    if (config.tunnels.length <= 1) return;
    const ts = status.tunnels?.[tunnelId];
    if (ts && (ts.state === 'running' || ts.state === 'starting')) {
      try {
        const st = await backend.stopTunnelByID(tunnelId);
        setStatus(st);
      } catch {
        // continue removal even if already stopped
      }
    }
    const nextTunnels = config.tunnels.filter((t) => t.id !== tunnelId);
    const fallbackId = nextTunnels[0].id;
    const nextNodes = config.nodes.map((n) =>
      n.tunnelId === tunnelId ? { ...n, tunnelId: fallbackId } : n,
    );
    persistConfig({ ...config, tunnels: nextTunnels, nodes: nextNodes });
  };

  const handleUpdateNode = (nodeId: string, patch: Partial<LocalNode>) => {
    const nextNodes = config.nodes.map((n) => (n.id === nodeId ? { ...n, ...patch } : n));
    persistConfig({ ...config, nodes: nextNodes });
  };

  const handleAddNode = (tunnelId?: string) => {
    const usedPorts = new Set(config.nodes.map((n) => n.port));
    const candidates = [3000, 8080, 5173, 8000, 8788, 9000];
    let nextPort = candidates.find((p) => !usedPorts.has(p));
    if (!nextPort) {
      nextPort = Math.min(65535, Math.max(...config.nodes.map((n) => n.port), 8787) + 1);
    }
    const defaultTunnelId = tunnelId || config.tunnels[0]?.id || 'tun-1';
    const newNode: LocalNode = {
      id: `node-${Date.now().toString(36)}`,
      tunnelId: defaultTunnelId,
      name: `服务 ${config.nodes.length + 1}`,
      host: '127.0.0.1',
      port: nextPort,
      scheme: 'http',
      enabled: true,
      subdomain: '',
      remotePort: 0,
      pathSuffix: '',
      publicHint: '',
    };
    const next = { ...config, nodes: [...config.nodes, newNode] };
    persistConfig(next);
    probeSingleNode(newNode);
  };

  const handleUpdatePortGroup = (
    oldKey: string,
    patch: { host: string; port: number; name: string; scheme: LocalNode['scheme'] },
  ) => {
    const nextNodes = config.nodes.map((n) =>
      `${n.host}:${n.port}` === oldKey ? { ...n, ...patch } : n,
    );
    persistConfig({ ...config, nodes: nextNodes });
  };

  const handleRemovePortGroup = async (endpointKey: string) => {
    const toRemove = config.nodes.filter((n) => `${n.host}:${n.port}` === endpointKey);
    const remaining = config.nodes.filter((n) => `${n.host}:${n.port}` !== endpointKey);
    if (remaining.length === 0) return;
    for (const n of toRemove) {
      const ns = status.nodes?.[n.id];
      if (ns && (ns.state === 'running' || ns.state === 'starting')) {
        try {
          const st = await backend.stopNode(n.id);
          setStatus(st);
        } catch {
          // ignore if already stopped
        }
      }
    }
    persistConfig({ ...config, nodes: remaining });
  };

  const handleTogglePortOnTunnel = async (
    endpoint: { host: string; port: number; name: string; scheme: LocalNode['scheme'] },
    tunnelId: string,
  ) => {
    setActionError('');
    const tun = config.tunnels.find((t) => t.id === tunnelId);
    if (!tun) return;
    if (tun.provider === 'cf-zt') {
      await handleToggleTunnelByID(tunnelId);
      return;
    }

    const existing = config.nodes.find(
      (n) => n.host === endpoint.host && n.port === endpoint.port && n.tunnelId === tunnelId,
    );
    if (existing) {
      await handleToggleNodeTunnel(existing.id);
      return;
    }

    // Auto-create a LocalNode binding for this port + tunnel and start it immediately!
    const newNode: LocalNode = {
      id: `node-${Date.now().toString(36)}`,
      tunnelId,
      name: endpoint.name,
      host: endpoint.host,
      port: endpoint.port,
      scheme: endpoint.scheme,
      enabled: true,
      subdomain: '',
      remotePort: 0,
      pathSuffix: '',
      publicHint: '',
    };
    const nextCfg: AppConfig = { ...config, nodes: [...config.nodes, newNode] };
    persistConfig(nextCfg);
    try {
      const st = await backend.startNode(nextCfg, newNode.id);
      setStatus(st);
    } catch (err) {
      setActionError(String(err));
    }
  };

  const handleRemoveNode = async (nodeId: string) => {
    if (config.nodes.length <= 1) return;
    const ns = status.nodes?.[nodeId];
    if (ns && (ns.state === 'running' || ns.state === 'starting')) {
      try {
        const st = await backend.stopNode(nodeId);
        setStatus(st);
      } catch {
        // ignore if already stopped
      }
    }
    const next = { ...config, nodes: config.nodes.filter((n) => n.id !== nodeId) };
    persistConfig(next);
  };

  const handleSelectFromGuide = (provider: TunnelProvider, openConfig: boolean) => {
    const meta = getProviderMeta(provider);
    if (guideMode === 'add') {
      const newTun: TunnelProfile = {
        id: `tun-${Date.now().toString(36)}`,
        name: `${meta.shortName} #${config.tunnels.length + 1}`,
        provider,
        serverAddr: '',
        serverPort: 7000,
        baseDomain: '',
        token: '',
        protocol: 'tcp',
        useCompression: false,
        cfToken: '',
        cfProtocol: 'http2',
        cfNoTlsVerify: false,
        cfExtraArgs: '',
      };
      const next: AppConfig = {
        ...config,
        hasGuided: true,
        tunnels: [...config.tunnels, newTun],
      };
      persistConfig(next);
      setGuideOpen(false);
      if (openConfig) {
        setEditingTunnelId(newTun.id);
      }
      return;
    }

    const targetId = guideTargetTunnelId || config.tunnels[0]?.id || 'tun-1';
    const nextTunnels = config.tunnels.map((t) =>
      t.id === targetId ? { ...t, provider, name: meta.name } : t,
    );
    persistConfig({
      ...config,
      provider: nextTunnels[0]?.provider ?? provider,
      hasGuided: true,
      tunnels: nextTunnels,
    });
    setGuideOpen(false);
    if (openConfig) {
      setEditingTunnelId(targetId);
    }
  };

  const handleDownloadCF = async () => {
    if (downloading) return;
    setDownloading(true);
    setActionError('');
    try {
      const bin = await backend.downloadCloudflared();
      setBinStatus(bin);
    } catch (err) {
      setActionError(String(err));
    } finally {
      setDownloading(false);
    }
  };

  // Global Master Switch (Start All / Stop All)
  const handleToggleAllTunnels = async () => {
    setActionError('');
    if (status.state === 'running' || status.state === 'starting') {
      try {
        const st = await backend.stopTunnel();
        setStatus(st);
      } catch (err) {
        setActionError(String(err));
      }
      return;
    }
    try {
      const st = await backend.startTunnel(config);
      setStatus(st);
    } catch (err) {
      setActionError(String(err));
    }
  };

  // Per-Tunnel Independent Start / Stop
  const handleToggleTunnelByID = async (tunnelId: string) => {
    setActionError('');
    const ts = status.tunnels?.[tunnelId];
    const tBusy = ts?.state === 'running' || ts?.state === 'starting';
    try {
      if (tBusy) {
        const st = await backend.stopTunnelByID(tunnelId);
        setStatus(st);
      } else {
        const st = await backend.startTunnelByID(config, tunnelId);
        setStatus(st);
      }
    } catch (err) {
      setActionError(String(err));
    }
  };

  // Per-Node Independent Hot Start / Stop
  const handleToggleNodeTunnel = async (nodeId: string) => {
    setActionError('');
    const ns = status.nodes?.[nodeId];
    const nodeBusy = ns?.state === 'running' || ns?.state === 'starting';
    try {
      if (nodeBusy) {
        const st = await backend.stopNode(nodeId);
        setStatus(st);
      } else {
        const st = await backend.startNode(config, nodeId);
        setStatus(st);
      }
    } catch (err) {
      setActionError(String(err));
    }
  };

  const getQuickFixLabel = (quickFix?: string): string => {
    switch (quickFix) {
      case 'ignore_precheck':
        return '跳过预检并启动';
      case 'switch_cf_http2':
        return '切为 HTTP/2 并重连';
      case 'switch_cf_zt':
        return '切换 Zero Trust';
      case 'enable_no_tls_verify':
        return '跳过 TLS 校验并重连';
      case 'switch_tcp':
        return '切回 TCP 并重连';
      case 'switch_wss':
        return config.protocol === 'wss' ? '切回 TCP 并重连' : '切换 WSS (443) 并重连';
      case 'open_engine_config':
        return '去配置引擎';
      default:
        return '一键修复';
    }
  };

  const handleQuickFix = async (hint: ErrorHint) => {
    setActionError('');
    const firstTunId = config.tunnels[0]?.id || 'tun-1';
    const restartWith = async (next: AppConfig) => {
      persistConfig(next);
      try {
        await backend.stopTunnel();
        const st = await backend.startTunnel(next);
        setStatus(st);
      } catch (err) {
        setActionError(String(err));
      }
    };

    switch (hint.quickFix) {
      case 'ignore_precheck':
        await restartWith({ ...config, precheckLocalPort: false });
        break;
      case 'switch_cf_http2':
        await restartWith({
          ...config,
          cfProtocol: 'http2',
          tunnels: config.tunnels.map((t) => ({ ...t, cfProtocol: 'http2' })),
        });
        break;
      case 'switch_cf_zt':
        handleUpdateTunnel(firstTunId, { provider: 'cf-zt' });
        setEditingTunnelId(firstTunId);
        break;
      case 'enable_no_tls_verify':
        await restartWith({
          ...config,
          cfNoTlsVerify: true,
          tunnels: config.tunnels.map((t) => ({ ...t, cfNoTlsVerify: true })),
        });
        break;
      case 'switch_tcp':
        await restartWith({
          ...config,
          protocol: 'tcp',
          tunnels: config.tunnels.map((t) => ({ ...t, protocol: 'tcp' })),
        });
        break;
      case 'switch_wss': {
        const nextProto = config.protocol === 'wss' || !config.baseDomain ? 'tcp' : 'wss';
        await restartWith({
          ...config,
          protocol: nextProto,
          tunnels: config.tunnels.map((t) => ({ ...t, protocol: nextProto })),
        });
        break;
      }
      case 'open_engine_config':
        setEditingTunnelId(firstTunId);
        break;
      default:
        break;
    }
  };

  const activeHint = status.errorHint;
  const isBusy = status.state === 'running' || status.state === 'starting';
  const runningTunnelsCount = Object.values(status.tunnels ?? {}).filter(
    (t) => t.state === 'running',
  ).length;

  const editingTunnel = editingTunnelId
    ? config.tunnels.find((t) => t.id === editingTunnelId) ?? null
    : null;
  const ztTunnel =
    config.tunnels.find((t) => t.id === ztTutorialTunnelId) ?? config.tunnels[0];

  return (
    <div className="h-screen w-screen flex flex-col bg-[#0b1120] text-slate-100 overflow-hidden">
      {/* Top Bar — Brand + Global Master Switch + Hover-reveal Icon Toolbar */}
      <header className="group/header shrink-0 h-11 px-5 border-b border-slate-800/70 bg-slate-950/60 flex items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <div className="flex items-center gap-2">
            <div className="w-6 h-6 rounded-md bg-gradient-to-br from-sky-400 to-emerald-400 flex items-center justify-center text-slate-950 font-bold text-[11px] shadow">
              TG
            </div>
            <div className="text-xs font-semibold tracking-tight text-slate-200">
              Tunnel GUI
            </div>
          </div>

          {/* Global Master Start All / Stop All Switch */}
          <button
            type="button"
            onClick={handleToggleAllTunnels}
            className={`px-2.5 py-1 rounded-lg text-[11px] font-semibold transition flex items-center gap-1.5 border ${
              isBusy
                ? 'bg-rose-500/15 hover:bg-rose-500/25 border-rose-500/40 text-rose-300'
                : 'bg-emerald-500/15 hover:bg-emerald-500/25 border-emerald-500/40 text-emerald-300'
            }`}
          >
            <span>{isBusy ? '■' : '▶'}</span>
            <span>
              {isBusy
                ? config.tunnels.length > 1
                  ? `全部停止 (${runningTunnelsCount}/${config.tunnels.length})`
                  : '全部停止'
                : config.tunnels.length > 1
                  ? `全部启动 (${config.tunnels.length} 隧道)`
                  : '全部启动'}
            </span>
          </button>
        </div>

        <div className="flex items-center gap-1 opacity-30 group-hover/header:opacity-100 focus-within:opacity-100 transition-opacity duration-200">
          {/* 3-Way View Mode Switcher: Topology Swimlanes / Port Matrix / Route List */}
          <div className="flex items-center bg-slate-900 border border-slate-800 rounded-lg p-0.5 mr-1">
            <button
              type="button"
              onClick={() => persistConfig({ ...config, viewMode: 'topology' })}
              title="按隧道泳道拓扑视图（支持拖拽关联 & 按住聚焦）"
              className={`p-1 rounded-md transition ${
                config.viewMode === 'topology'
                  ? 'bg-slate-800 text-sky-300'
                  : 'text-slate-500 hover:text-slate-300'
              }`}
            >
              <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <circle cx="5" cy="6" r="2.5" />
                <circle cx="5" cy="18" r="2.5" />
                <circle cx="19" cy="12" r="2.5" />
                <path d="M7.5 6C12 6 12 12 16.5 12" />
                <path d="M7.5 18C12 18 12 12 16.5 12" />
              </svg>
            </button>
            <button
              type="button"
              onClick={() => persistConfig({ ...config, viewMode: 'port' })}
              title="按本机端口聚合视图（单端口对应多隧道矩阵，零交叉）"
              className={`p-1 rounded-md transition ${
                config.viewMode === 'port'
                  ? 'bg-slate-800 text-sky-300'
                  : 'text-slate-500 hover:text-slate-300'
              }`}
            >
              <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <rect x="3" y="3" width="18" height="8" rx="2" />
                <rect x="3" y="13" width="18" height="8" rx="2" />
              </svg>
            </button>
            <button
              type="button"
              onClick={() => persistConfig({ ...config, viewMode: 'list' })}
              title="极简通道列表视图"
              className={`p-1 rounded-md transition ${
                config.viewMode === 'list'
                  ? 'bg-slate-800 text-sky-300'
                  : 'text-slate-500 hover:text-slate-300'
              }`}
            >
              <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <line x1="8" y1="6" x2="21" y2="6" />
                <line x1="8" y1="12" x2="21" y2="12" />
                <line x1="8" y1="18" x2="21" y2="18" />
                <circle cx="4" cy="6" r="1" fill="currentColor" />
                <circle cx="4" cy="12" r="1" fill="currentColor" />
                <circle cx="4" cy="18" r="1" fill="currentColor" />
              </svg>
            </button>
          </div>

          <button
            type="button"
            onClick={() => {
              setGuideMode('add');
              setGuideOpen(true);
            }}
            title="新增并行隧道（向导）"
            className="p-1.5 rounded-lg text-slate-300 hover:text-amber-300 hover:bg-slate-800/80 transition"
          >
            <svg className="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
              <circle cx="12" cy="12" r="10" />
              <line x1="12" y1="8" x2="12" y2="16" />
              <line x1="8" y1="12" x2="16" y2="12" />
            </svg>
          </button>
          <button
            type="button"
            onClick={() => {
              setAdvTab('settings');
              setAdvOpen(true);
            }}
            title="全局高级设置"
            className="p-1.5 rounded-lg text-slate-300 hover:text-sky-300 hover:bg-slate-800/80 transition"
          >
            <svg className="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
              <circle cx="12" cy="12" r="3" />
              <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
            </svg>
          </button>
          <button
            type="button"
            onClick={() => {
              setAdvTab('logs');
              setAdvOpen(true);
            }}
            title={`实时日志 (${logs.length})`}
            className="relative p-1.5 rounded-lg text-slate-300 hover:text-sky-300 hover:bg-slate-800/80 transition"
          >
            <svg className="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
              <polyline points="4 17 10 11 4 5" />
              <line x1="12" y1="19" x2="20" y2="19" />
            </svg>
            {logs.length > 0 && (
              <span className="absolute top-1 right-1 w-1.5 h-1.5 rounded-full bg-sky-400" />
            )}
          </button>
        </div>
      </header>

      {/* Diagnostic / Action Error Banner */}
      {(activeHint || actionError) && (
        <div className="shrink-0 px-5 pt-3">
          <div className="rounded-xl border border-rose-500/40 bg-rose-950/35 px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="text-xs font-semibold text-rose-200">
                {activeHint ? activeHint.title : '操作提示'}
              </div>
              <div className="text-[11px] text-rose-200/80 mt-0.5">
                {activeHint ? activeHint.detail : actionError}
              </div>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              {activeHint?.quickFix && (
                <button
                  type="button"
                  onClick={() => handleQuickFix(activeHint)}
                  className="px-2.5 py-1 rounded-lg bg-rose-500 hover:bg-rose-400 text-white text-xs font-semibold transition"
                >
                  {getQuickFixLabel(activeHint.quickFix)}
                </button>
              )}
              <button
                type="button"
                onClick={() => setActionError('')}
                className="text-rose-300/70 hover:text-rose-100 text-xs px-1"
              >
                ✕
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Proactive Local-Offline Warning Banner: tunnel is online, but local port stopped listening */}
      {(() => {
        const offlineRunningNodes = config.nodes.filter((n) => {
          const ns = status.nodes?.[n.id];
          const probe = localProbes[n.id];
          return ns?.state === 'running' && probe && !probe.reachable;
        });
        if (offlineRunningNodes.length === 0) return null;
        return (
          <div className="px-4 pt-2 shrink-0">
            <div className="rounded-xl border border-amber-500/40 bg-amber-950/35 px-3.5 py-2 flex items-center justify-between gap-3">
              <div className="min-w-0 text-xs text-amber-200 truncate">
                <span className="font-semibold">⚠ 健康巡检预警：</span>
                <span>
                  隧道正常在线，但本机端口{' '}
                  {offlineRunningNodes.map((n) => `:${n.port}`).join('、')}{' '}
                  当前未检测到监听服务（外部访问将返回 502）。
                </span>
              </div>
              <button
                type="button"
                onClick={() => probeAllNodes(config.nodes)}
                className="shrink-0 text-[11px] px-2.5 py-1 rounded-lg bg-amber-500/20 hover:bg-amber-500/30 border border-amber-400/40 text-amber-200 font-medium transition"
              >
                立即复检
              </button>
            </div>
          </div>
        );
      })()}

      {/* Main Visual Workspace: Topology Swimlanes / Port Matrix / Route List */}
      {config.viewMode === 'port' ? (
        <PortCentricView
          config={config}
          status={status}
          localProbes={localProbes}
          binStatus={binStatus}
          onUpdateNode={handleUpdateNode}
          onUpdatePortGroup={handleUpdatePortGroup}
          onAddNode={handleAddNode}
          onRemovePortGroup={handleRemovePortGroup}
          onProbeNode={probeSingleNode}
          onTogglePortOnTunnel={handleTogglePortOnTunnel}
          onOpenEngineDrawer={(tid) => setEditingTunnelId(tid)}
          onAddTunnel={() => {
            setGuideMode('add');
            setGuideOpen(true);
          }}
        />
      ) : config.viewMode === 'list' ? (
        <RouteListView
          config={config}
          status={status}
          localProbes={localProbes}
          binStatus={binStatus}
          downloading={downloading}
          dlProgress={dlProgress}
          onUpdateNode={handleUpdateNode}
          onAddNode={handleAddNode}
          onRemoveNode={handleRemoveNode}
          onProbeNode={probeSingleNode}
          onToggleTunnelByID={handleToggleTunnelByID}
          onToggleNodeTunnel={handleToggleNodeTunnel}
          onOpenEngineDrawer={(tid) => setEditingTunnelId(tid)}
          onAddTunnel={() => {
            setGuideMode('add');
            setGuideOpen(true);
          }}
          onRemoveTunnel={handleRemoveTunnel}
          onDownloadCF={handleDownloadCF}
        />
      ) : (
        <TopologyCanvas
          config={config}
          status={status}
          localProbes={localProbes}
          binStatus={binStatus}
          downloading={downloading}
          dlProgress={dlProgress}
          now={now}
          onUpdateNode={handleUpdateNode}
          onAddNode={handleAddNode}
          onRemoveNode={handleRemoveNode}
          onProbeNode={probeSingleNode}
          onToggleTunnelByID={handleToggleTunnelByID}
          onToggleNodeTunnel={handleToggleNodeTunnel}
          onOpenEngineDrawer={(tid) => setEditingTunnelId(tid)}
          onOpenGuideForTunnel={(tid) => {
            setGuideMode('edit');
            setGuideTargetTunnelId(tid);
            setGuideOpen(true);
          }}
          onAddTunnel={() => {
            setGuideMode('add');
            setGuideOpen(true);
          }}
          onRemoveTunnel={handleRemoveTunnel}
          onDownloadCF={handleDownloadCF}
        />
      )}

      {/* Smart Guide Modal (Switch current tunnel OR Add a new parallel tunnel) */}
      <GuideModal
        open={guideOpen}
        currentProvider={
          config.tunnels.find((t) => t.id === guideTargetTunnelId)?.provider ?? config.provider
        }
        onSelect={handleSelectFromGuide}
        onClose={() => {
          setGuideOpen(false);
          if (!config.hasGuided) {
            persistConfig({ ...config, hasGuided: true });
          }
        }}
      />

      {/* Per-Tunnel Configuration Drawer */}
      <EngineDrawer
        open={editingTunnel !== null}
        tunnel={editingTunnel}
        config={config}
        isRunning={
          editingTunnel
            ? status.tunnels?.[editingTunnel.id]?.state === 'running' ||
              status.tunnels?.[editingTunnel.id]?.state === 'starting'
            : false
        }
        binStatus={binStatus}
        downloading={downloading}
        dlProgress={dlProgress}
        onUpdateTunnel={handleUpdateTunnel}
        onDownloadCF={handleDownloadCF}
        onOpenVPSDeploy={() => {
          setEditingTunnelId(null);
          setVpsModalOpen(true);
        }}
        onOpenZTTutorial={() => {
          if (editingTunnel) setZtTutorialTunnelId(editingTunnel.id);
          setEditingTunnelId(null);
          setZtTutorialOpen(true);
        }}
        onClose={() => setEditingTunnelId(null)}
      />

      {/* Pinnable Step-by-Step Cloudflare Zero Trust Tutorial */}
      <CFZeroTrustTutorialModal
        open={ztTutorialOpen}
        cfToken={ztTunnel?.cfToken ?? ''}
        samplePort={config.nodes[0]?.port || 8787}
        tunnelState={ztTunnel ? status.tunnels?.[ztTunnel.id]?.state ?? 'stopped' : status.state}
        onSaveToken={(token) => {
          if (ztTunnel) handleUpdateTunnel(ztTunnel.id, { cfToken: token });
        }}
        onConnectNow={async (token) => {
          if (!ztTunnel) return;
          const nextTunnels = config.tunnels.map((t) =>
            t.id === ztTunnel.id ? { ...t, provider: 'cf-zt' as TunnelProvider, cfToken: token } : t,
          );
          const next: AppConfig = { ...config, tunnels: nextTunnels };
          persistConfig(next);
          const st = await backend.startTunnelByID(next, ztTunnel.id);
          setStatus(st);
        }}
        onClose={() => setZtTutorialOpen(false)}
      />

      {/* Global Advanced Settings & Logs Drawer */}
      <AdvancedDrawer
        open={advOpen}
        initialTab={advTab}
        config={config}
        logs={logs}
        onChangeConfig={persistConfig}
        onClearLogs={() => {
          backend.clearLogs().catch(() => {});
          setLogs([]);
        }}
        onClose={() => setAdvOpen(false)}
      />

      {/* One-Click SSH VPS Deploy Modal */}
      <VPSModal
        open={vpsModalOpen}
        initialTab="install"
        config={config}
        isActive={isBusy}
        onClose={() => setVpsModalOpen(false)}
        onApplyConfig={async (patch) => {
          const targetIdx = Math.max(
            0,
            config.tunnels.findIndex(
              (t) => t.provider === 'frp-https' || t.provider === 'frp-tcp',
            ),
          );
          const nextTunnels = config.tunnels.map((t, i) =>
            i === targetIdx
              ? {
                  ...t,
                  provider: 'frp-https' as TunnelProvider,
                  serverAddr: patch.serverAddr ?? t.serverAddr,
                  serverPort: patch.serverPort ?? t.serverPort,
                  baseDomain: patch.baseDomain ?? t.baseDomain,
                  token: patch.token ?? t.token,
                }
              : t,
          );
          persistConfig({ ...config, ...patch, tunnels: nextTunnels, hasGuided: true });
        }}
      />
    </div>
  );
}
