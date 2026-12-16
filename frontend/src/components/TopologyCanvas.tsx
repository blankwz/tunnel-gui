import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
  AppConfig,
  BinaryStatus,
  DownloadProgress,
  getProviderMeta,
  LocalNode,
  LocalTargetStatus,
  PublicProbeResult,
  TargetScheme,
  TunnelStatus,
} from '../types';
import { backend } from '../wailsBridge';

interface TopologyCanvasProps {
  config: AppConfig;
  status: TunnelStatus;
  localProbes: Record<string, LocalTargetStatus>;
  binStatus: BinaryStatus | null;
  downloading: boolean;
  dlProgress: DownloadProgress | null;
  durationText: string;
  onUpdateNode: (nodeId: string, patch: Partial<LocalNode>) => void;
  onAddNode: () => void;
  onRemoveNode: (nodeId: string) => void;
  onProbeNode: (node: LocalNode) => void;
  onToggleTunnel: () => void;
  onToggleNodeTunnel: (nodeId: string) => void;
  onOpenEngineDrawer: () => void;
  onOpenGuide: () => void;
  onDownloadCF: () => void;
}

interface LineColorTheme {
  stroke: string;
  glow: string;
  dot: string;
  accent: string;
}

// Each local->tunnel->remote line gets its own consistent color so multi-line topologies stay unmistakable.
const LINE_PALETTE: LineColorTheme[] = [
  { stroke: '#34d399', glow: '#10b981', dot: 'bg-emerald-400', accent: 'border-l-emerald-400/80' },
  { stroke: '#38bdf8', glow: '#0ea5e9', dot: 'bg-sky-400', accent: 'border-l-sky-400/80' },
  { stroke: '#a78bfa', glow: '#8b5cf6', dot: 'bg-violet-400', accent: 'border-l-violet-400/80' },
  { stroke: '#fbbf24', glow: '#f59e0b', dot: 'bg-amber-400', accent: 'border-l-amber-400/80' },
  { stroke: '#f472b6', glow: '#ec4899', dot: 'bg-pink-400', accent: 'border-l-pink-400/80' },
  { stroke: '#2dd4bf', glow: '#14b8a6', dot: 'bg-teal-400', accent: 'border-l-teal-400/80' },
];

interface LinePath {
  id: string;
  d: string;
  color: LineColorTheme;
  state: 'stopped' | 'starting' | 'running' | 'error' | 'disabled';
}

function buildFullUrl(baseUrl: string, suffix: string): string {
  const cleanBase = baseUrl.trim().replace(/\/+$/, '');
  const cleanSuffix = suffix.trim();
  if (!cleanBase || !cleanSuffix) return cleanBase;
  if (cleanSuffix.startsWith('/') || cleanSuffix.startsWith('?') || cleanSuffix.startsWith('#')) {
    return `${cleanBase}${cleanSuffix}`;
  }
  return `${cleanBase}/${cleanSuffix}`;
}

/* Compact 14px inline SVG icons */
const IconPlay = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="currentColor">
    <path d="M8 5.14v14l11-7-11-7z" />
  </svg>
);
const IconStop = () => (
  <svg className="w-3 h-3" viewBox="0 0 24 24" fill="currentColor">
    <rect x="5" y="5" width="14" height="14" rx="2.5" />
  </svg>
);
const IconEdit = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M12 20h9" />
    <path d="M16.5 3.5a2.121 2.121 0 1 1 3 3L7 19l-4 1 1-4Z" />
  </svg>
);
const IconTrash = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M3 6h18" />
    <path d="M8 6V4h8v2" />
    <path d="M19 6l-1 14H6L5 6" />
  </svg>
);
const IconCopy = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <rect x="9" y="9" width="13" height="13" rx="2" />
    <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
  </svg>
);
const IconCheck = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round">
    <path d="M20 6 9 17l-5-5" />
  </svg>
);
const IconExternal = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" />
    <polyline points="15 3 21 3 21 9" />
    <line x1="10" y1="14" x2="21" y2="3" />
  </svg>
);
const IconPulse = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <polyline points="22 12 18 12 15 21 9 3 6 12 2 12" />
  </svg>
);
const IconSliders = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <line x1="4" y1="21" x2="4" y2="14" />
    <line x1="4" y1="10" x2="4" y2="3" />
    <line x1="12" y1="21" x2="12" y2="12" />
    <line x1="12" y1="8" x2="12" y2="3" />
    <line x1="20" y1="21" x2="20" y2="16" />
    <line x1="20" y1="12" x2="20" y2="3" />
    <line x1="1" y1="14" x2="7" y2="14" />
    <line x1="9" y1="8" x2="15" y2="8" />
    <line x1="17" y1="16" x2="23" y2="16" />
  </svg>
);
const IconCompass = () => (
  <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <circle cx="12" cy="12" r="10" />
    <polygon points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76" />
  </svg>
);

export default function TopologyCanvas({
  config,
  status,
  localProbes,
  binStatus,
  downloading,
  dlProgress,
  durationText,
  onUpdateNode,
  onAddNode,
  onRemoveNode,
  onProbeNode,
  onToggleTunnel,
  onToggleNodeTunnel,
  onOpenEngineDrawer,
  onOpenGuide,
  onDownloadCF,
}: TopologyCanvasProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const hubRef = useRef<HTMLDivElement | null>(null);
  const localRefs = useRef<Record<string, HTMLDivElement | null>>({});
  const remoteRefs = useRef<Record<string, HTMLDivElement | null>>({});

  const [lines, setLines] = useState<LinePath[]>([]);
  const [svgSize, setSvgSize] = useState({ w: 0, h: 0 });
  const [editingLocalId, setEditingLocalId] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [publicProbes, setPublicProbes] = useState<Record<string, PublicProbeResult>>({});

  const isRunning = status.state === 'running';
  const isStarting = status.state === 'starting';
  const isBusy = isRunning || isStarting;
  const meta = getProviderMeta(config.provider);
  const isCF = config.provider === 'cf-quick' || config.provider === 'cf-zt';
  const supportsPerNode = config.provider !== 'cf-zt';

  const runningNodeCount = config.nodes.filter(
    (n) => status.nodes?.[n.id]?.state === 'running',
  ).length;
  const enabledNodeCount = config.nodes.filter((n) => n.enabled).length;

  const engineReady = (() => {
    if (config.provider === 'cf-quick') return Boolean(binStatus?.installed);
    if (config.provider === 'cf-zt') return Boolean(binStatus?.installed && config.cfToken.trim());
    if (config.provider === 'frp-https') {
      return Boolean(config.serverAddr && config.baseDomain && config.token);
    }
    return Boolean(config.serverAddr && config.token);
  })();

  const engineSubtitle = (() => {
    if (config.provider === 'cf-quick') {
      return binStatus?.installed ? 'HTTP/2 已就绪 · 免账号' : '需下载 cloudflared 组件';
    }
    if (config.provider === 'cf-zt') {
      if (!binStatus?.installed) return '需下载 cloudflared 组件';
      return config.cfToken ? 'Token 已配置 · 固定域名' : '待填入 Zero Trust Token';
    }
    if (config.provider === 'frp-https') {
      return config.baseDomain
        ? `*.${config.baseDomain} (${config.protocol.toUpperCase()})`
        : '待配置 VPS 与域名';
    }
    return config.serverAddr
      ? `${config.serverAddr}:${config.serverPort} (TCP)`
      : '待配置 VPS 地址与 Token';
  })();

  const recomputeLines = useCallback(() => {
    const root = containerRef.current;
    const hub = hubRef.current;
    if (!root || !hub) return;

    const rootRect = root.getBoundingClientRect();
    const hubRect = hub.getBoundingClientRect();
    setSvgSize({ w: rootRect.width, h: rootRect.height });

    const hubLeftX = hubRect.left - rootRect.left;
    const hubRightX = hubRect.right - rootRect.left;
    const hubMidY = hubRect.top - rootRect.top + hubRect.height / 2;

    const nextLines: LinePath[] = [];
    const hintSeg = status.errorHint?.segment;

    config.nodes.forEach((node, idx) => {
      const color = LINE_PALETTE[idx % LINE_PALETTE.length];
      const lEl = localRefs.current[node.id];
      const rEl = remoteRefs.current[node.id];
      const ns = status.nodes?.[node.id];

      let leftState: LinePath['state'] = 'stopped';
      let rightState: LinePath['state'] = 'stopped';

      if (!node.enabled && ns?.state !== 'running' && ns?.state !== 'starting') {
        leftState = 'disabled';
        rightState = 'disabled';
      } else if (ns?.state === 'running') {
        leftState = 'running';
        rightState = 'running';
      } else if (ns?.state === 'starting') {
        leftState = 'starting';
        rightState = 'starting';
      } else if (ns?.state === 'error') {
        const seg = ns.errorHint?.segment ?? hintSeg;
        leftState = seg === 'local' || seg === 'tunnel' || !seg ? 'error' : 'stopped';
        rightState = seg === 'remote' || seg === 'tunnel' ? 'error' : 'stopped';
      }

      if (lEl) {
        const lr = lEl.getBoundingClientRect();
        const x1 = lr.right - rootRect.left;
        const y1 = lr.top - rootRect.top + lr.height / 2;
        const dx = Math.max(22, (hubLeftX - x1) * 0.52);
        nextLines.push({
          id: `L-${node.id}`,
          d: `M ${x1} ${y1} C ${x1 + dx} ${y1}, ${hubLeftX - dx} ${hubMidY}, ${hubLeftX} ${hubMidY}`,
          color,
          state: leftState,
        });
      }

      if (rEl) {
        const rr = rEl.getBoundingClientRect();
        const x2 = rr.left - rootRect.left;
        const y2 = rr.top - rootRect.top + rr.height / 2;
        const dx = Math.max(22, (x2 - hubRightX) * 0.52);
        nextLines.push({
          id: `R-${node.id}`,
          d: `M ${hubRightX} ${hubMidY} C ${hubRightX + dx} ${hubMidY}, ${x2 - dx} ${y2}, ${x2} ${y2}`,
          color,
          state: rightState,
        });
      }
    });

    setLines(nextLines);
  }, [config.nodes, status]);

  useLayoutEffect(() => {
    recomputeLines();
    const id = requestAnimationFrame(recomputeLines);
    return () => cancelAnimationFrame(id);
  }, [recomputeLines, editingLocalId, config.provider]);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => recomputeLines());
    ro.observe(el);
    window.addEventListener('resize', recomputeLines);
    return () => {
      ro.disconnect();
      window.removeEventListener('resize', recomputeLines);
    };
  }, [recomputeLines]);

  const handleCopy = async (nodeId: string, url: string) => {
    if (!url) return;
    await backend.copyText(url);
    setCopiedId(nodeId);
    setTimeout(() => setCopiedId((prev) => (prev === nodeId ? null : prev)), 1500);
  };

  const handleTestPublic = async (nodeId: string, url: string, remotePort: number) => {
    if (!url || testingId === nodeId) return;
    setTestingId(nodeId);
    try {
      const res = await backend.testPublicEndpoint(url, config.provider, config.serverAddr, remotePort);
      setPublicProbes((prev) => ({ ...prev, [nodeId]: res }));
    } catch (err) {
      setPublicProbes((prev) => ({
        ...prev,
        [nodeId]: { ok: false, statusCode: 0, latencyMs: 0, summary: String(err) },
      }));
    } finally {
      setTestingId((prev) => (prev === nodeId ? null : prev));
    }
  };

  const getStrokeStyle = (line: LinePath) => {
    switch (line.state) {
      case 'running':
        return { stroke: line.color.stroke, glow: line.color.glow, width: 2.3, dash: '7 5', animated: true, opacity: 0.95 };
      case 'starting':
        return { stroke: line.color.stroke, glow: line.color.glow, width: 2, dash: '4 6', animated: true, opacity: 0.8 };
      case 'error':
        return { stroke: '#fb7185', glow: '#f43f5e', width: 2.2, dash: '4 4', animated: false, opacity: 0.95 };
      case 'disabled':
        return { stroke: '#334155', glow: 'none', width: 1.2, dash: '3 5', animated: false, opacity: 0.35 };
      default:
        // Idle lines still show a subtle hint of their own line color so mapping is clear at a glance
        return { stroke: line.color.stroke, glow: 'none', width: 1.5, dash: '4 5', animated: false, opacity: 0.38 };
    }
  };

  const errSeg = status.errorHint?.segment;

  return (
    <div
      ref={containerRef}
      className="relative flex-1 min-h-0 overflow-y-auto px-5 py-4"
      style={{
        backgroundImage:
          'radial-gradient(circle at 1px 1px, rgba(148, 163, 184, 0.09) 1px, transparent 0)',
        backgroundSize: '20px 20px',
      }}
    >
      {/* Dynamic SVG Connector Layer */}
      <svg
        className="pointer-events-none absolute inset-0 z-0"
        width={svgSize.w}
        height={svgSize.h}
      >
        {lines.map((line) => {
          const st = getStrokeStyle(line);
          return (
            <g key={line.id}>
              {line.state === 'running' && (
                <path
                  d={line.d}
                  fill="none"
                  stroke={st.glow}
                  strokeWidth={6}
                  strokeOpacity={0.16}
                />
              )}
              <path
                d={line.d}
                fill="none"
                stroke={st.stroke}
                strokeWidth={st.width}
                strokeDasharray={st.dash}
                strokeOpacity={st.opacity}
                strokeLinecap="round"
                className={st.animated ? 'animate-dash-flow' : ''}
              />
            </g>
          );
        })}
      </svg>

      {/* 3-Column Topology Grid */}
      <div className="relative z-10 grid grid-cols-[minmax(190px,1fr)_205px_minmax(210px,1fr)] gap-9 items-center min-h-full">
        {/* ==================== COLUMN 1: LOCAL NODES ==================== */}
        <div className="group/localcol space-y-2.5 min-w-0">
          <div className="flex items-center justify-between px-1">
            <div className="flex items-center gap-1.5">
              <span className="w-1.5 h-1.5 rounded-full bg-sky-400" />
              <span className="text-[11px] font-semibold text-slate-300">本机节点</span>
              <span className="text-[10px] text-slate-500">({config.nodes.length})</span>
            </div>
            <button
              type="button"
              onClick={onAddNode}
              title="添加本机端口节点"
              className="opacity-40 group-hover/localcol:opacity-100 px-1.5 py-0.5 rounded-md text-[11px] text-sky-300 hover:bg-sky-500/15 transition"
            >
              + 端口
            </button>
          </div>

          <div className="space-y-2.5">
            {config.nodes.map((node, idx) => {
              const color = LINE_PALETTE[idx % LINE_PALETTE.length];
              const probe = localProbes[node.id];
              const ns = status.nodes?.[node.id];
              const nodeRunning = ns?.state === 'running';
              const nodeStarting = ns?.state === 'starting';
              const nodeBusy = nodeRunning || nodeStarting;
              const isEditing = editingLocalId === node.id;
              const hasLocalErr =
                ns?.state === 'error' && (ns.errorHint?.segment === 'local' || errSeg === 'local');
              const isCustomHost = node.host !== '127.0.0.1' && node.host !== 'localhost';

              return (
                <div
                  key={node.id}
                  ref={(el) => {
                    localRefs.current[node.id] = el;
                  }}
                  className={`group relative rounded-xl border border-l-[3px] transition shadow-sm ${color.accent} ${
                    !node.enabled && !nodeBusy
                      ? 'bg-slate-900/40 border-slate-800/70 opacity-55'
                      : hasLocalErr
                        ? 'bg-rose-950/30 border-rose-500/60'
                        : nodeRunning
                          ? 'bg-slate-900/95 border-slate-700/90'
                          : 'bg-slate-900/85 border-slate-800 hover:border-slate-700'
                  }`}
                >
                  {/* Node Main Row — Port is primary, IP is subordinate */}
                  <div className="px-3 py-2 flex items-center justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      {/* Row 1: Port Hero + tiny http badge + name */}
                      <div className="flex items-center gap-1.5 min-w-0">
                        <button
                          type="button"
                          onClick={() => onProbeNode(node)}
                          title={
                            probe
                              ? probe.reachable
                                ? `端口在线 (${probe.latencyMs}ms) · 点击复检`
                                : `未检测到本地监听 · 点击复检`
                              : '点击检测本地端口'
                          }
                          className={`w-2 h-2 rounded-full shrink-0 transition ${
                            probe?.reachable
                              ? `${color.dot} shadow-[0_0_6px_rgba(255,255,255,0.35)]`
                              : 'bg-slate-600 hover:bg-slate-400'
                          }`}
                        />
                        <span className="text-[15px] font-bold font-mono text-slate-50 tracking-tight shrink-0">
                          :{node.port}
                        </span>
                        <span className="text-[9px] uppercase leading-none px-1 py-0.5 rounded bg-slate-800/90 text-slate-400 border border-slate-700/60 shrink-0">
                          {node.scheme}
                        </span>
                        {node.name && (
                          <span className="text-[11px] text-slate-400 truncate">
                            {node.name}
                          </span>
                        )}
                      </div>

                      {/* Row 2: Subordinate IP + offline hint */}
                      <div className="flex items-center gap-2 mt-0.5 pl-3.5">
                        <span
                          className={`text-[10px] font-mono truncate ${
                            isCustomHost ? 'text-sky-300/80' : 'text-slate-500'
                          }`}
                        >
                          {node.host}
                        </span>
                        {probe && !probe.reachable && (
                          <span className="text-[9px] text-amber-400/80 shrink-0">未监听</span>
                        )}
                      </div>
                    </div>

                    {/* Hover-reveal Icon Actions (stay visible while editing or running) */}
                    <div
                      className={`flex items-center gap-1 shrink-0 transition-opacity duration-150 ${
                        isEditing || nodeBusy
                          ? 'opacity-100'
                          : 'opacity-0 group-hover:opacity-100 focus-within:opacity-100'
                      }`}
                    >
                      {/* Per-line independent Start / Stop */}
                      {supportsPerNode && (
                        <button
                          type="button"
                          onClick={() =>
                            !nodeBusy && !engineReady
                              ? onOpenEngineDrawer()
                              : onToggleNodeTunnel(node.id)
                          }
                          title={nodeBusy ? '停止此线路' : '单独启动此线路'}
                          className={`p-1.5 rounded-lg border transition ${
                            nodeBusy
                              ? 'bg-rose-500/15 border-rose-500/40 text-rose-300 hover:bg-rose-500/25'
                              : 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300 hover:bg-emerald-500/25'
                          }`}
                        >
                          {nodeBusy ? <IconStop /> : <IconPlay />}
                        </button>
                      )}

                      <button
                        type="button"
                        disabled={nodeBusy}
                        onClick={() => setEditingLocalId(isEditing ? null : node.id)}
                        title={isEditing ? '收起编辑' : '编辑端口与地址'}
                        className={`p-1.5 rounded-lg border transition ${
                          isEditing
                            ? 'bg-sky-500/20 border-sky-400/60 text-sky-200'
                            : 'bg-slate-800/80 border-slate-700/70 text-slate-300 hover:text-slate-100 hover:bg-slate-800'
                        } ${nodeBusy ? 'opacity-30 cursor-not-allowed' : ''}`}
                      >
                        <IconEdit />
                      </button>

                      {config.nodes.length > 1 && (
                        <button
                          type="button"
                          disabled={nodeBusy}
                          onClick={() => onRemoveNode(node.id)}
                          title="删除节点"
                          className="p-1.5 rounded-lg bg-slate-800/60 hover:bg-rose-500/20 text-slate-400 hover:text-rose-300 disabled:opacity-30 transition"
                        >
                          <IconTrash />
                        </button>
                      )}
                    </div>
                  </div>

                  {/* Inline Editor */}
                  {isEditing && !nodeBusy && (
                    <div className="px-3 pb-3 pt-2 border-t border-slate-800/80 space-y-2 bg-slate-950/50 rounded-b-xl">
                      <div className="grid grid-cols-3 gap-1.5">
                        <div>
                          <label className="block text-[10px] text-slate-400 mb-0.5">端口</label>
                          <input
                            type="number"
                            value={node.port}
                            onChange={(e) =>
                              onUpdateNode(node.id, { port: Number(e.target.value) || 0 })
                            }
                            onBlur={() => onProbeNode(node)}
                            className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 font-mono focus:border-sky-400 focus:outline-none"
                          />
                        </div>
                        <div className="col-span-2">
                          <label className="block text-[10px] text-slate-400 mb-0.5">本机地址</label>
                          <input
                            type="text"
                            value={node.host}
                            onChange={(e) => onUpdateNode(node.id, { host: e.target.value })}
                            placeholder="127.0.0.1"
                            className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 font-mono focus:border-sky-400 focus:outline-none"
                          />
                        </div>
                      </div>
                      <div className="grid grid-cols-3 gap-1.5">
                        <div className="col-span-2">
                          <label className="block text-[10px] text-slate-400 mb-0.5">备注</label>
                          <input
                            type="text"
                            value={node.name}
                            onChange={(e) => onUpdateNode(node.id, { name: e.target.value })}
                            placeholder="如 MCP / Web"
                            className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                          />
                        </div>
                        <div>
                          <label className="block text-[10px] text-slate-400 mb-0.5">协议</label>
                          <select
                            value={node.scheme}
                            onChange={(e) =>
                              onUpdateNode(node.id, { scheme: e.target.value as TargetScheme })
                            }
                            className="w-full rounded-md bg-slate-950 border border-slate-700 px-1.5 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                          >
                            <option value="http">HTTP</option>
                            <option value="https">HTTPS</option>
                          </select>
                        </div>
                      </div>
                      <label className="flex items-center justify-between pt-1 text-[11px] text-slate-400 cursor-pointer">
                        <span>纳入中央「一键全部启动」</span>
                        <input
                          type="checkbox"
                          checked={node.enabled}
                          onChange={(e) => onUpdateNode(node.id, { enabled: e.target.checked })}
                          className="h-3.5 w-3.5 accent-emerald-500"
                        />
                      </label>
                    </div>
                  )}
                </div>
              );
            })}
          </div>

          <button
            type="button"
            onClick={onAddNode}
            className="opacity-50 hover:opacity-100 w-full py-1.5 rounded-xl border border-dashed border-slate-700/80 hover:border-sky-400/60 hover:bg-sky-500/5 text-[11px] text-slate-400 hover:text-sky-300 transition"
          >
            + 添加本机端口
          </button>
        </div>

        {/* ==================== COLUMN 2: TUNNEL HUB NODE ==================== */}
        <div className="flex flex-col items-center">
          <div
            ref={hubRef}
            className={`group/hub w-full rounded-2xl border p-3.5 shadow-xl transition relative ${
              status.state === 'error' && errSeg === 'tunnel'
                ? 'bg-rose-950/35 border-rose-500/70'
                : isRunning
                  ? 'bg-slate-900 border-emerald-500/50 shadow-emerald-950/40'
                  : isStarting
                    ? 'bg-slate-900 border-amber-400/60'
                    : 'bg-slate-900 border-slate-800 hover:border-slate-700'
            }`}
          >
            {/* Top label + hover icon actions */}
            <div className="flex items-center justify-between gap-1 mb-2">
              <span className={`text-[10px] font-semibold px-2 py-0.5 rounded-full border ${meta.badgeColor}`}>
                {meta.shortName}
              </span>

              <div className="flex items-center gap-1">
                {/* Hover-reveal Engine Config & Guide icons */}
                <button
                  type="button"
                  onClick={onOpenEngineDrawer}
                  title="配置隧道引擎"
                  className="opacity-0 group-hover/hub:opacity-100 p-1 rounded-md text-slate-400 hover:text-sky-300 hover:bg-slate-800 transition"
                >
                  <IconSliders />
                </button>
                <button
                  type="button"
                  disabled={isBusy}
                  onClick={onOpenGuide}
                  title="切换隧道向导"
                  className="opacity-0 group-hover/hub:opacity-100 p-1 rounded-md text-slate-400 hover:text-sky-300 hover:bg-slate-800 transition disabled:opacity-20"
                >
                  <IconCompass />
                </button>
              </div>
            </div>

            <div className="text-[13px] font-semibold text-slate-100">{meta.name}</div>
            <div className="flex items-center justify-between gap-1 mt-1">
              <span className="text-[10px] text-slate-400 truncate" title={engineSubtitle}>
                {engineSubtitle}
              </span>
              <span
                className={`text-[10px] font-mono shrink-0 ${
                  isRunning
                    ? 'text-emerald-400'
                    : isStarting
                      ? 'text-amber-300'
                      : status.state === 'error'
                        ? 'text-rose-400'
                        : 'text-slate-500'
                }`}
              >
                {isRunning
                  ? durationText
                  : isStarting
                    ? '连接中'
                    : status.state === 'error'
                      ? '异常'
                      : '待命'}
              </span>
            </div>

            {/* Inline cloudflared download shortcut if missing */}
            {isCF && binStatus && !binStatus.installed && (
              <div className="mt-2.5">
                <button
                  type="button"
                  disabled={downloading}
                  onClick={onDownloadCF}
                  className="w-full py-1.5 rounded-lg bg-sky-500/20 hover:bg-sky-500/30 border border-sky-400/50 text-sky-200 text-[11px] font-medium transition disabled:opacity-50"
                >
                  {downloading
                    ? `下载中 ${dlProgress?.percent ? `${Math.round(dlProgress.percent)}%` : '...'}`
                    : '⬇ 一键下载 cloudflared'}
                </button>
              </div>
            )}

            {/* Master Switch: Start All / Stop All */}
            <button
              type="button"
              onClick={!isBusy && !engineReady ? onOpenEngineDrawer : onToggleTunnel}
              className={`mt-3 w-full py-2 rounded-xl text-xs font-semibold transition shadow-md flex items-center justify-center gap-1.5 ${
                isBusy
                  ? 'bg-rose-500/90 hover:bg-rose-500 text-white'
                  : !engineReady
                    ? 'bg-amber-500/90 hover:bg-amber-400 text-slate-950'
                    : 'bg-emerald-500 hover:bg-emerald-400 text-slate-950'
              }`}
            >
              {isBusy ? <IconStop /> : <IconPlay />}
              <span>
                {isRunning
                  ? config.nodes.length > 1
                    ? `停止全部 (${runningNodeCount}/${config.nodes.length})`
                    : '停止隧道'
                  : isStarting
                    ? '取消连接'
                    : !engineReady
                      ? '先完成引擎配置'
                      : config.nodes.length > 1
                        ? `全部启动 (${enabledNodeCount})`
                        : '一键启动'}
              </span>
            </button>
          </div>
        </div>

        {/* ==================== COLUMN 3: REMOTE NODES ==================== */}
        <div className="space-y-2.5 min-w-0">
          <div className="flex items-center justify-between px-1">
            <div className="flex items-center gap-1.5">
              <span className="w-1.5 h-1.5 rounded-full bg-emerald-400" />
              <span className="text-[11px] font-semibold text-slate-300">远程节点</span>
            </div>
            <span className="text-[10px] text-slate-500">公网入口</span>
          </div>

          <div className="space-y-2.5">
            {config.nodes.map((node, idx) => {
              const color = LINE_PALETTE[idx % LINE_PALETTE.length];
              const ns = status.nodes?.[node.id];
              const rawUrl = ns?.publicUrl || (config.provider === 'cf-zt' ? node.publicHint : '');
              const fullUrl = buildFullUrl(rawUrl, node.pathSuffix);
              const nodeRunning = ns?.state === 'running' && Boolean(rawUrl);
              const nodeBusy = ns?.state === 'running' || ns?.state === 'starting';
              const hasRemoteErr =
                ns?.state === 'error' && (ns.errorHint?.segment === 'remote' || errSeg === 'remote');

              return (
                <div
                  key={node.id}
                  ref={(el) => {
                    remoteRefs.current[node.id] = el;
                  }}
                  className={`group rounded-xl border border-l-[3px] px-3 py-2 transition shadow-sm ${color.accent} ${
                    !node.enabled && !nodeBusy
                      ? 'bg-slate-900/40 border-slate-800/70 opacity-50'
                      : hasRemoteErr
                        ? 'bg-rose-950/30 border-rose-500/60'
                        : nodeRunning
                          ? 'bg-slate-900/95 border-slate-700/90'
                          : 'bg-slate-900/85 border-slate-800 hover:border-slate-700'
                  }`}
                >
                  {nodeRunning ? (
                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[10px] font-medium text-slate-300 flex items-center gap-1.5">
                          <span className={`w-1.5 h-1.5 rounded-full ${color.dot}`} />
                          公网在线
                        </span>
                        {/* Hover-reveal Test, Copy & Open icon buttons */}
                        <div
                          className={`flex items-center gap-1 transition-opacity duration-150 ${
                            copiedId === node.id || testingId === node.id
                              ? 'opacity-100'
                              : 'opacity-40 group-hover:opacity-100'
                          }`}
                        >
                          <button
                            type="button"
                            disabled={testingId === node.id}
                            onClick={() =>
                              handleTestPublic(node.id, fullUrl, ns?.remotePort || node.remotePort)
                            }
                            title="测试公网连通性"
                            className={`p-1 rounded-md transition ${
                              testingId === node.id
                                ? 'bg-amber-500/20 text-amber-300 animate-pulse'
                                : 'bg-slate-800 hover:bg-slate-700 text-amber-300'
                            }`}
                          >
                            <IconPulse />
                          </button>
                          <button
                            type="button"
                            onClick={() => handleCopy(node.id, fullUrl)}
                            title={copiedId === node.id ? '已复制' : '复制公网地址'}
                            className={`p-1 rounded-md transition ${
                              copiedId === node.id
                                ? 'bg-emerald-500 text-slate-950'
                                : 'bg-slate-800 hover:bg-slate-700 text-slate-200'
                            }`}
                          >
                            {copiedId === node.id ? <IconCheck /> : <IconCopy />}
                          </button>
                          {(fullUrl.startsWith('http://') || fullUrl.startsWith('https://')) && (
                            <button
                              type="button"
                              onClick={() => backend.openUrl(fullUrl)}
                              title="在浏览器中打开"
                              className="p-1 rounded-md bg-slate-800 hover:bg-slate-700 text-sky-300 transition"
                            >
                              <IconExternal />
                            </button>
                          )}
                        </div>
                      </div>
                      <div
                        className="text-[11px] font-mono text-slate-100 break-all select-text bg-slate-950/70 rounded-lg px-2 py-1 border border-slate-800/90"
                        title={fullUrl}
                      >
                        {fullUrl}
                      </div>
                      {publicProbes[node.id] && (
                        <div
                          className={`rounded-lg px-2 py-1.5 text-[10px] border leading-relaxed ${
                            publicProbes[node.id].ok
                              ? 'bg-emerald-950/40 border-emerald-500/30 text-emerald-300'
                              : 'bg-rose-950/40 border-rose-500/35 text-rose-200'
                          }`}
                        >
                          <div className="font-medium">{publicProbes[node.id].summary}</div>
                          {publicProbes[node.id].advice && (
                            <div className="text-slate-300 mt-0.5">{publicProbes[node.id].advice}</div>
                          )}
                        </div>
                      )}
                    </div>
                  ) : (
                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between gap-1">
                        <span className="text-[11px] text-slate-400 truncate font-mono">
                          {config.provider === 'cf-quick' && '*.trycloudflare.com'}
                          {config.provider === 'cf-zt' && 'CF Zero Trust'}
                          {config.provider === 'frp-https' &&
                            (node.subdomain
                              ? `${node.subdomain}.${config.baseDomain || '域名'}`
                              : `*.${config.baseDomain || '域名'}`)}
                          {config.provider === 'frp-tcp' &&
                            `${config.serverAddr || 'VPS_IP'}:${node.remotePort || '自动'}`}
                        </span>
                        {ns?.state === 'starting' && (
                          <span className="text-[10px] text-amber-300 shrink-0">连接中...</span>
                        )}
                      </div>

                      <div className="flex items-center gap-1.5">
                        {config.provider === 'frp-https' && (
                          <input
                            type="text"
                            disabled={nodeBusy}
                            value={node.subdomain}
                            onChange={(e) => onUpdateNode(node.id, { subdomain: e.target.value })}
                            placeholder="子域(留空随机)"
                            className="flex-1 min-w-0 rounded-md bg-slate-950/80 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none disabled:opacity-40"
                          />
                        )}
                        {config.provider === 'frp-tcp' && (
                          <input
                            type="number"
                            disabled={nodeBusy}
                            value={node.remotePort || ''}
                            onChange={(e) =>
                              onUpdateNode(node.id, { remotePort: Number(e.target.value) || 0 })
                            }
                            placeholder="远程端口(0=自动)"
                            className="flex-1 min-w-0 rounded-md bg-slate-950/80 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none disabled:opacity-40"
                          />
                        )}
                        {config.provider === 'cf-zt' && (
                          <>
                            <input
                              type="text"
                              value={node.publicHint}
                              onChange={(e) => onUpdateNode(node.id, { publicHint: e.target.value })}
                              placeholder="填已绑定的公网域名"
                              className="flex-1 min-w-0 rounded-md bg-slate-950/80 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                            />
                            <button
                              type="button"
                              onClick={() => backend.openUrl('https://one.dash.cloudflare.com/')}
                              title="前往 Cloudflare 控制台添加或修改内网路由"
                              className="shrink-0 px-1.5 py-1 rounded-md bg-slate-800 hover:bg-slate-700 text-[10px] text-sky-300 transition"
                            >
                              配路由↗
                            </button>
                          </>
                        )}
                        {config.provider !== 'frp-tcp' && (
                          <input
                            type="text"
                            value={node.pathSuffix}
                            onChange={(e) => onUpdateNode(node.id, { pathSuffix: e.target.value })}
                            placeholder="后缀 /mcp"
                            className="w-24 shrink-0 rounded-md bg-slate-950/80 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                          />
                        )}
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}
