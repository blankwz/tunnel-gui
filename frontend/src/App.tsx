import React, { useCallback, useEffect, useState } from 'react';
import {
  AppConfig,
  BinaryStatus,
  DEFAULT_CONFIG,
  DownloadProgress,
  ErrorHint,
  LocalNode,
  LocalTargetStatus,
  LogEntry,
  TunnelProvider,
  TunnelStatus,
} from './types';
import { backend } from './wailsBridge';
import TopologyCanvas from './components/TopologyCanvas';
import RouteListView from './components/RouteListView';
import GuideModal from './components/GuideModal';
import EngineDrawer from './components/EngineDrawer';
import AdvancedDrawer from './components/AdvancedDrawer';
import CFZeroTrustTutorialModal from './components/CFZeroTrustTutorialModal';
import VPSModal from './VPSModal';

const MAX_UI_LOGS = 500;

function formatDuration(startedAt: number, now: number): string {
  if (!startedAt || now < startedAt) return '00:00:00';
  const totalSec = Math.floor((now - startedAt) / 1000);
  const h = Math.floor(totalSec / 3600);
  const m = Math.floor((totalSec % 3600) / 60);
  const s = totalSec % 60;
  return [h, m, s].map((v) => String(v).padStart(2, '0')).join(':');
}

export default function App() {
  const [config, setConfig] = useState<AppConfig>(DEFAULT_CONFIG);
  const [status, setStatus] = useState<TunnelStatus>({
    state: 'stopped',
    provider: 'cf-quick',
    publicUrl: '',
    startedAt: 0,
    error: '',
    errorHint: null,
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
  const [engineDrawerOpen, setEngineDrawerOpen] = useState(false);
  const [advOpen, setAdvOpen] = useState(false);
  const [advTab, setAdvTab] = useState<'settings' | 'logs'>('settings');
  const [vpsModalOpen, setVpsModalOpen] = useState(false);
  const [ztTutorialOpen, setZtTutorialOpen] = useState(false);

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

  // Initial load & Wails event subscriptions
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
        // Open the smart guide automatically on first launch
        if (!cfg.hasGuided) {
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

  // Running timer tick
  useEffect(() => {
    if (status.state !== 'running' && status.state !== 'starting') return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [status.state]);

  const persistConfig = useCallback((next: AppConfig) => {
    setConfig(next);
    backend.saveConfig(next).catch(() => {});
  }, []);

  const handleUpdateNode = (nodeId: string, patch: Partial<LocalNode>) => {
    const nextNodes = config.nodes.map((n) => (n.id === nodeId ? { ...n, ...patch } : n));
    persistConfig({ ...config, nodes: nextNodes });
  };

  const handleAddNode = () => {
    const usedPorts = new Set(config.nodes.map((n) => n.port));
    const candidates = [3000, 8080, 5173, 8000, 8788, 9000];
    let nextPort = candidates.find((p) => !usedPorts.has(p));
    if (!nextPort) {
      nextPort = Math.min(65535, Math.max(...config.nodes.map((n) => n.port), 8787) + 1);
    }
    const newNode: LocalNode = {
      id: `node-${Date.now().toString(36)}`,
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

  const handleRemoveNode = (nodeId: string) => {
    if (config.nodes.length <= 1) return;
    const next = { ...config, nodes: config.nodes.filter((n) => n.id !== nodeId) };
    persistConfig(next);
  };

  const handleSelectFromGuide = (provider: TunnelProvider, openConfig: boolean) => {
    const next: AppConfig = { ...config, provider, hasGuided: true };
    persistConfig(next);
    setGuideOpen(false);
    if (openConfig) {
      setEngineDrawerOpen(true);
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

  const handleToggleTunnel = async () => {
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
        await restartWith({ ...config, cfProtocol: 'http2' });
        break;
      case 'switch_cf_zt':
        persistConfig({ ...config, provider: 'cf-zt' });
        setEngineDrawerOpen(true);
        break;
      case 'enable_no_tls_verify':
        await restartWith({ ...config, cfNoTlsVerify: true });
        break;
      case 'switch_tcp':
        await restartWith({ ...config, protocol: 'tcp' });
        break;
      case 'switch_wss':
        // Smart guard: never suggest WSS again if already on WSS or without a baseDomain
        if (config.protocol === 'wss' || !config.baseDomain) {
          await restartWith({ ...config, protocol: 'tcp' });
        } else {
          await restartWith({ ...config, protocol: 'wss' });
        }
        break;
      case 'open_engine_config':
        setEngineDrawerOpen(true);
        break;
      default:
        break;
    }
  };

  const activeHint = status.errorHint;
  const isBusy = status.state === 'running' || status.state === 'starting';

  return (
    <div className="h-screen w-screen flex flex-col bg-[#0b1120] text-slate-100 overflow-hidden">
      {/* Top Bar — Hover-reveal clean icon toolbar */}
      <header className="group/header shrink-0 h-11 px-5 border-b border-slate-800/70 bg-slate-950/60 flex items-center justify-between">
        <div className="flex items-center gap-2.5">
          <div className="w-6 h-6 rounded-md bg-gradient-to-br from-sky-400 to-emerald-400 flex items-center justify-center text-slate-950 font-bold text-[11px] shadow">
            TG
          </div>
          <div className="text-xs font-semibold tracking-tight text-slate-200">
            Tunnel GUI
          </div>
        </div>

        <div className="flex items-center gap-1 opacity-25 group-hover/header:opacity-100 focus-within:opacity-100 transition-opacity duration-200">
          {/* 1-Click View Mode Switcher: Topology vs Route List */}
          <div className="flex items-center bg-slate-900 border border-slate-800 rounded-lg p-0.5 mr-1">
            <button
              type="button"
              onClick={() => persistConfig({ ...config, viewMode: 'topology' })}
              title="节点连线拓扑视图"
              className={`p-1 rounded-md transition ${
                config.viewMode !== 'list'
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
            disabled={isBusy}
            onClick={() => setGuideOpen(true)}
            title="隧道向导"
            className="p-1.5 rounded-lg text-slate-300 hover:text-sky-300 hover:bg-slate-800/80 transition disabled:opacity-30"
          >
            <svg className="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
              <circle cx="12" cy="12" r="10" />
              <polygon points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76" />
            </svg>
          </button>
          <button
            type="button"
            onClick={() => {
              setAdvTab('settings');
              setAdvOpen(true);
            }}
            title="高级设置"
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

      {/* Main Visual Workspace: Topology Canvas or Compact Route List */}
      {config.viewMode === 'list' ? (
        <RouteListView
          config={config}
          status={status}
          localProbes={localProbes}
          binStatus={binStatus}
          downloading={downloading}
          dlProgress={dlProgress}
          durationText={formatDuration(status.startedAt, now)}
          onUpdateNode={handleUpdateNode}
          onAddNode={handleAddNode}
          onRemoveNode={handleRemoveNode}
          onProbeNode={probeSingleNode}
          onToggleTunnel={handleToggleTunnel}
          onToggleNodeTunnel={handleToggleNodeTunnel}
          onOpenEngineDrawer={() => setEngineDrawerOpen(true)}
          onOpenGuide={() => setGuideOpen(true)}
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
          durationText={formatDuration(status.startedAt, now)}
          onUpdateNode={handleUpdateNode}
          onAddNode={handleAddNode}
          onRemoveNode={handleRemoveNode}
          onProbeNode={probeSingleNode}
          onToggleTunnel={handleToggleTunnel}
          onToggleNodeTunnel={handleToggleNodeTunnel}
          onOpenEngineDrawer={() => setEngineDrawerOpen(true)}
          onOpenGuide={() => setGuideOpen(true)}
          onDownloadCF={handleDownloadCF}
        />
      )}

      {/* Smart Guide Modal */}
      <GuideModal
        open={guideOpen}
        currentProvider={config.provider}
        onSelect={handleSelectFromGuide}
        onClose={() => {
          setGuideOpen(false);
          if (!config.hasGuided) {
            persistConfig({ ...config, hasGuided: true });
          }
        }}
      />

      {/* Engine Configuration Drawer */}
      <EngineDrawer
        open={engineDrawerOpen}
        config={config}
        isRunning={isBusy}
        binStatus={binStatus}
        downloading={downloading}
        dlProgress={dlProgress}
        onChangeConfig={persistConfig}
        onDownloadCF={handleDownloadCF}
        onOpenVPSDeploy={() => {
          setEngineDrawerOpen(false);
          setVpsModalOpen(true);
        }}
        onOpenZTTutorial={() => {
          setEngineDrawerOpen(false);
          setZtTutorialOpen(true);
        }}
        onClose={() => setEngineDrawerOpen(false)}
      />

      {/* Pinnable Step-by-Step Cloudflare Zero Trust Tutorial */}
      <CFZeroTrustTutorialModal
        open={ztTutorialOpen}
        cfToken={config.cfToken}
        samplePort={config.nodes[0]?.port || 8787}
        tunnelState={status.state}
        onSaveToken={(token) => persistConfig({ ...config, cfToken: token })}
        onConnectNow={async (token) => {
          const next: AppConfig = { ...config, provider: 'cf-zt', cfToken: token };
          persistConfig(next);
          const st = await backend.startTunnel(next);
          setStatus(st);
        }}
        onClose={() => setZtTutorialOpen(false)}
      />

      {/* Advanced Settings & Logs Drawer */}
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

      {/* Reused One-Click SSH VPS Deploy Modal */}
      <VPSModal
        open={vpsModalOpen}
        initialTab="install"
        config={config}
        isActive={isBusy}
        onClose={() => setVpsModalOpen(false)}
        onApplyConfig={async (patch) => {
          persistConfig({ ...config, ...patch, provider: 'frp-https', hasGuided: true });
        }}
      />
    </div>
  );
}
