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
  TunnelProfile,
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
  now: number;
  onUpdateNode: (nodeId: string, patch: Partial<LocalNode>) => void;
  onAddNode: (tunnelId?: string) => void;
  onRemoveNode: (nodeId: string) => void;
  onProbeNode: (node: LocalNode) => void;
  onToggleTunnelByID: (tunnelId: string) => void;
  onToggleNodeTunnel: (nodeId: string) => void;
  onOpenEngineDrawer: (tunnelId: string) => void;
  onOpenGuideForTunnel: (tunnelId: string) => void;
  onAddTunnel: () => void;
  onRemoveTunnel: (tunnelId: string) => void;
  onDownloadCF: () => void;
}

interface LineColorTheme {
  stroke: string;
  glow: string;
  dot: string;
  accent: string;
}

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
  dimmed: boolean;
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

function formatDuration(startedAt: number, now: number): string {
  if (!startedAt || now < startedAt) return '00:00:00';
  const totalSec = Math.floor((now - startedAt) / 1000);
  const h = Math.floor(totalSec / 3600);
  const m = Math.floor((totalSec % 3600) / 60);
  const s = totalSec % 60;
  return [h, m, s].map((v) => String(v).padStart(2, '0')).join(':');
}

function isTunnelReady(tun: TunnelProfile, binStatus: BinaryStatus | null): boolean {
  if (tun.provider === 'cf-quick') return Boolean(binStatus?.installed);
  if (tun.provider === 'cf-zt') return Boolean(binStatus?.installed && tun.cfToken.trim());
  if (tun.provider === 'frp-https') return Boolean(tun.serverAddr && tun.baseDomain && tun.token);
  return Boolean(tun.serverAddr && tun.token);
}

function getTunnelSubtitle(tun: TunnelProfile, binStatus: BinaryStatus | null): string {
  if (tun.provider === 'cf-quick') {
    return binStatus?.installed ? 'HTTP/2 · 免账号' : '需下载 cloudflared';
  }
  if (tun.provider === 'cf-zt') {
    if (!binStatus?.installed) return '需下载 cloudflared';
    return tun.cfToken ? 'Token 已配 · 固定域名' : '待填 Zero Trust Token';
  }
  if (tun.provider === 'frp-https') {
    return tun.baseDomain ? `*.${tun.baseDomain} (${tun.protocol.toUpperCase()})` : '待配 VPS 与域名';
  }
  return tun.serverAddr ? `${tun.serverAddr}:${tun.serverPort} (TCP)` : '待配 VPS 与 Token';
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
const IconGrip = () => (
  <svg className="w-3 h-3" viewBox="0 0 24 24" fill="currentColor">
    <circle cx="9" cy="6" r="1.5" />
    <circle cx="15" cy="6" r="1.5" />
    <circle cx="9" cy="12" r="1.5" />
    <circle cx="15" cy="12" r="1.5" />
    <circle cx="9" cy="18" r="1.5" />
    <circle cx="15" cy="18" r="1.5" />
  </svg>
);

export default function TopologyCanvas({
  config,
  status,
  localProbes,
  binStatus,
  downloading,
  dlProgress,
  now,
  onUpdateNode,
  onAddNode,
  onRemoveNode,
  onProbeNode,
  onToggleTunnelByID,
  onToggleNodeTunnel,
  onOpenEngineDrawer,
  onOpenGuideForTunnel,
  onAddTunnel,
  onRemoveTunnel,
  onDownloadCF,
}: TopologyCanvasProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const hubRefs = useRef<Record<string, HTMLDivElement | null>>({});
  const localRefs = useRef<Record<string, HTMLDivElement | null>>({});
  const remoteRefs = useRef<Record<string, HTMLDivElement | null>>({});

  const [lines, setLines] = useState<LinePath[]>([]);
  const [svgSize, setSvgSize] = useState({ w: 0, h: 0 });
  const [editingLocalId, setEditingLocalId] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [publicProbes, setPublicProbes] = useState<Record<string, PublicProbeResult>>({});

  // Press-to-focus & Drag-and-drop re-wiring state
  const [holdingNodeId, setHoldingNodeId] = useState<string | null>(null);
  const [draggingNodeId, setDraggingNodeId] = useState<string | null>(null);
  const [dragOverTunnelId, setDragOverTunnelId] = useState<string | null>(null);

  const tunnels = config.tunnels.length > 0 ? config.tunnels : [];
  const holdingNode = holdingNodeId
    ? config.nodes.find((n) => n.id === holdingNodeId) ?? null
    : null;
  // While actively holding (and not dragging across tunnels), dim unrelated tunnel swimlanes
  const focusedTunnelId = holdingNode && !draggingNodeId ? holdingNode.tunnelId : null;

  useEffect(() => {
    const clearHold = () => setHoldingNodeId(null);
    window.addEventListener('pointerup', clearHold);
    window.addEventListener('pointercancel', clearHold);
    return () => {
      window.removeEventListener('pointerup', clearHold);
      window.removeEventListener('pointercancel', clearHold);
    };
  }, []);

  const recomputeLines = useCallback(() => {
    const root = containerRef.current;
    if (!root) return;

    const rootRect = root.getBoundingClientRect();
    setSvgSize({ w: rootRect.width, h: rootRect.height });

    const nextLines: LinePath[] = [];

    config.nodes.forEach((node, idx) => {
      const color = LINE_PALETTE[idx % LINE_PALETTE.length];
      const lEl = localRefs.current[node.id];
      const rEl = remoteRefs.current[node.id];
      const hubEl = hubRefs.current[node.tunnelId] ?? hubRefs.current[tunnels[0]?.id];
      if (!hubEl) return;

      const hubRect = hubEl.getBoundingClientRect();
      const hubLeftX = hubRect.left - rootRect.left;
      const hubRightX = hubRect.right - rootRect.left;
      const hubMidY = hubRect.top - rootRect.top + hubRect.height / 2;

      const ns = status.nodes?.[node.id];
      const ts = status.tunnels?.[node.tunnelId];
      const hintSeg = ns?.errorHint?.segment ?? ts?.errorHint?.segment ?? status.errorHint?.segment;
      const dimmed = Boolean(focusedTunnelId && node.tunnelId !== focusedTunnelId);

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
        leftState = hintSeg === 'local' || hintSeg === 'tunnel' || !hintSeg ? 'error' : 'stopped';
        rightState = hintSeg === 'remote' || hintSeg === 'tunnel' ? 'error' : 'stopped';
      }

      if (lEl) {
        const lr = lEl.getBoundingClientRect();
        const x1 = lr.right - rootRect.left;
        const y1 = lr.top - rootRect.top + lr.height / 2;
        const dx = Math.max(20, (hubLeftX - x1) * 0.52);
        nextLines.push({
          id: `L-${node.id}`,
          d: `M ${x1} ${y1} C ${x1 + dx} ${y1}, ${hubLeftX - dx} ${hubMidY}, ${hubLeftX} ${hubMidY}`,
          color,
          state: leftState,
          dimmed,
        });
      }

      if (rEl) {
        const rr = rEl.getBoundingClientRect();
        const x2 = rr.left - rootRect.left;
        const y2 = rr.top - rootRect.top + rr.height / 2;
        const dx = Math.max(20, (x2 - hubRightX) * 0.52);
        nextLines.push({
          id: `R-${node.id}`,
          d: `M ${hubRightX} ${hubMidY} C ${hubRightX + dx} ${hubMidY}, ${x2 - dx} ${y2}, ${x2} ${y2}`,
          color,
          state: rightState,
          dimmed,
        });
      }
    });

    setLines(nextLines);
  }, [config.nodes, status, tunnels, focusedTunnelId]);

  useLayoutEffect(() => {
    recomputeLines();
    const id = requestAnimationFrame(recomputeLines);
    return () => cancelAnimationFrame(id);
  }, [recomputeLines, editingLocalId, config.tunnels, publicProbes, draggingNodeId]);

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

  const handleTestPublic = async (
    nodeId: string,
    url: string,
    tun: TunnelProfile,
    remotePort: number,
  ) => {
    if (!url || testingId === nodeId) return;
    setTestingId(nodeId);
    try {
      const res = await backend.testPublicEndpoint(url, tun.provider, tun.serverAddr, remotePort);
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
    const mult = line.dimmed ? 0.12 : 1;
    switch (line.state) {
      case 'running':
        return { stroke: line.color.stroke, glow: line.color.glow, width: 2.3, dash: '7 5', animated: true, opacity: 0.95 * mult };
      case 'starting':
        return { stroke: line.color.stroke, glow: line.color.glow, width: 2, dash: '4 6', animated: true, opacity: 0.8 * mult };
      case 'error':
        return { stroke: '#fb7185', glow: '#f43f5e', width: 2.2, dash: '4 4', animated: false, opacity: 0.95 * mult };
      case 'disabled':
        return { stroke: '#334155', glow: 'none', width: 1.2, dash: '3 5', animated: false, opacity: 0.35 * mult };
      default:
        return { stroke: line.color.stroke, glow: 'none', width: 1.5, dash: '4 5', animated: false, opacity: 0.4 * mult };
    }
  };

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
              {line.state === 'running' && !line.dimmed && (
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

      {/* Tunnel-Grouped Swimlanes: Each tunnel stays grouped with its own local & remote nodes */}
      <div className="relative z-10 space-y-4">
        {tunnels.map((tun) => {
          const meta = getProviderMeta(tun.provider);
          const ts = status.tunnels?.[tun.id];
          const tRunning = ts?.state === 'running';
          const tStarting = ts?.state === 'starting';
          const tBusy = tRunning || tStarting;
          const tErr = ts?.state === 'error';
          const ready = isTunnelReady(tun, binStatus);
          const isCF = tun.provider === 'cf-quick' || tun.provider === 'cf-zt';
          const supportsPerNode = tun.provider !== 'cf-zt';

          const swimNodes = config.nodes
            .map((node, globalIdx) => ({ node, globalIdx }))
            .filter(({ node }) => node.tunnelId === tun.id);
          const boundRunning = swimNodes.filter(
            ({ node }) => status.nodes?.[node.id]?.state === 'running',
          ).length;

          const isDimmedByHold = Boolean(focusedTunnelId && focusedTunnelId !== tun.id);
          const isDropTarget = Boolean(
            draggingNodeId &&
              config.nodes.find((n) => n.id === draggingNodeId)?.tunnelId !== tun.id,
          );
          const isDragOver = dragOverTunnelId === tun.id && isDropTarget;

          return (
            <div
              key={tun.id}
              onDragOver={(e) => {
                if (!isDropTarget) return;
                e.preventDefault();
                if (dragOverTunnelId !== tun.id) setDragOverTunnelId(tun.id);
              }}
              onDragLeave={(e) => {
                if (!e.currentTarget.contains(e.relatedTarget as Node)) {
                  setDragOverTunnelId((prev) => (prev === tun.id ? null : prev));
                }
              }}
              onDrop={(e) => {
                e.preventDefault();
                const droppedId = draggingNodeId || e.dataTransfer.getData('text/plain');
                if (droppedId && isDropTarget) {
                  onUpdateNode(droppedId, { tunnelId: tun.id });
                }
                setDraggingNodeId(null);
                setDragOverTunnelId(null);
                setHoldingNodeId(null);
              }}
              className={`rounded-2xl border p-3.5 transition-all duration-200 ${
                isDragOver
                  ? 'bg-sky-500/15 border-sky-400/80 ring-2 ring-sky-400/40 scale-[1.005]'
                  : isDropTarget
                    ? 'bg-slate-900/50 border-dashed border-sky-500/45'
                    : isDimmedByHold
                      ? 'bg-slate-950/20 border-slate-800/30 opacity-15 scale-[0.985]'
                      : 'bg-slate-950/35 border-slate-800/70'
              }`}
            >
              {isDropTarget && (
                <div className="mb-2 text-center text-[11px] font-medium text-sky-300">
                  {isDragOver
                    ? `松手即可将节点关联到「${tun.name}」`
                    : `拖到这里切换至「${tun.name}」`}
                </div>
              )}

              <div className="grid grid-cols-[minmax(190px,1fr)_210px_minmax(215px,1fr)] gap-8 items-center">
                {/* LEFT: Local Nodes belonging to this Tunnel */}
                <div className="group/lcol space-y-2 min-w-0">
                  {swimNodes.length === 0 ? (
                    <button
                      type="button"
                      onClick={() => onAddNode(tun.id)}
                      className="w-full py-5 rounded-xl border border-dashed border-slate-800 hover:border-sky-400/50 text-xs text-slate-500 hover:text-sky-300 transition"
                    >
                      + 为此隧道添加本机端口（或拖入已有节点）
                    </button>
                  ) : (
                    swimNodes.map(({ node, globalIdx }) => {
                      const color = LINE_PALETTE[globalIdx % LINE_PALETTE.length];
                      const probe = localProbes[node.id];
                      const ns = status.nodes?.[node.id];
                      const nodeRunning = ns?.state === 'running';
                      const nodeStarting = ns?.state === 'starting';
                      const nodeBusy = nodeRunning || nodeStarting;
                      const isEditing = editingLocalId === node.id;
                      const isCustomHost = node.host !== '127.0.0.1' && node.host !== 'localhost';

                      return (
                        <div
                          key={node.id}
                          ref={(el) => {
                            localRefs.current[node.id] = el;
                          }}
                          draggable={!nodeBusy && tunnels.length > 1}
                          onPointerDown={(e) => {
                            const tag = (e.target as HTMLElement).tagName;
                            if (['INPUT', 'SELECT', 'BUTTON', 'TEXTAREA'].includes(tag)) return;
                            if (tunnels.length > 1) setHoldingNodeId(node.id);
                          }}
                          onDragStart={(e) => {
                            if (nodeBusy) {
                              e.preventDefault();
                              return;
                            }
                            setDraggingNodeId(node.id);
                            setHoldingNodeId(null);
                            e.dataTransfer.setData('text/plain', node.id);
                            e.dataTransfer.effectAllowed = 'move';
                          }}
                          onDragEnd={() => {
                            setDraggingNodeId(null);
                            setDragOverTunnelId(null);
                            setHoldingNodeId(null);
                          }}
                          className={`group relative rounded-xl border border-l-[3px] transition shadow-sm ${color.accent} ${
                            draggingNodeId === node.id
                              ? 'opacity-40 scale-95'
                              : !node.enabled && !nodeBusy
                                ? 'bg-slate-900/40 border-slate-800/70 opacity-55'
                                : nodeRunning
                                  ? 'bg-slate-900/95 border-slate-700/90'
                                  : 'bg-slate-900/85 border-slate-800 hover:border-slate-700'
                          } ${!nodeBusy && tunnels.length > 1 ? 'cursor-grab active:cursor-grabbing' : ''}`}
                        >
                          <div className="px-2.5 py-2 flex items-center justify-between gap-1.5">
                            <div className="min-w-0 flex-1 flex items-start gap-1.5">
                              {!nodeBusy && tunnels.length > 1 && (
                                <span
                                  title="按住聚焦关联，拖动可切换隧道"
                                  className="mt-1 text-slate-600 opacity-0 group-hover:opacity-100 transition shrink-0"
                                >
                                  <IconGrip />
                                </span>
                              )}
                              <div className="min-w-0 flex-1">
                                <div className="flex items-center gap-1.5 min-w-0">
                                  <button
                                    type="button"
                                    onClick={() => onProbeNode(node)}
                                    title={
                                      probe
                                        ? probe.reachable
                                          ? `端口在线 (${probe.latencyMs}ms) · 点击复检`
                                          : '未检测到本地监听 · 点击复检'
                                        : '点击检测本地端口'
                                    }
                                    className={`w-2 h-2 rounded-full shrink-0 ${
                                      probe?.reachable ? color.dot : 'bg-slate-600 hover:bg-slate-400'
                                    }`}
                                  />
                                  <span className="text-[15px] font-bold font-mono text-slate-50 shrink-0">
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
                                <div className="flex items-center gap-2 mt-0.5 pl-3.5">
                                  <span
                                    className={`text-[10px] font-mono truncate ${
                                      isCustomHost ? 'text-sky-300/80' : 'text-slate-500'
                                    }`}
                                  >
                                    {node.host}
                                  </span>
                                  {probe && !probe.reachable && (
                                    <span
                                      className={`text-[9px] shrink-0 ${
                                        ns?.state === 'running'
                                          ? 'px-1.5 py-0.2 rounded bg-amber-500/20 border border-amber-500/40 text-amber-300 font-medium'
                                          : 'text-amber-400/80'
                                      }`}
                                      title={
                                        ns?.state === 'running'
                                          ? '隧道已在线，但本机目标端口无监听服务，外部访问将返回 502'
                                          : '未检测到本地监听服务'
                                      }
                                    >
                                      {ns?.state === 'running' ? '⚠ 隧道在线·本机离线' : '未监听'}
                                    </span>
                                  )}
                                </div>
                              </div>
                            </div>

                            <div
                              className={`flex items-center gap-1 shrink-0 transition-opacity ${
                                isEditing || nodeBusy
                                  ? 'opacity-100'
                                  : 'opacity-0 group-hover:opacity-100 focus-within:opacity-100'
                              }`}
                            >
                              {supportsPerNode && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    !nodeBusy && !ready
                                      ? onOpenEngineDrawer(tun.id)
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
                                title="编辑节点"
                                className={`p-1.5 rounded-lg border transition ${
                                  isEditing
                                    ? 'bg-sky-500/20 border-sky-400/60 text-sky-200'
                                    : 'bg-slate-800/80 border-slate-700/70 text-slate-300 hover:bg-slate-800'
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
                                    className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                                  />
                                </div>
                                <div>
                                  <label className="block text-[10px] text-slate-400 mb-0.5">协议</label>
                                  <select
                                    value={node.scheme}
                                    onChange={(e) =>
                                      onUpdateNode(node.id, {
                                        scheme: e.target.value as TargetScheme,
                                      })
                                    }
                                    className="w-full rounded-md bg-slate-950 border border-slate-700 px-1.5 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                                  >
                                    <option value="http">HTTP</option>
                                    <option value="https">HTTPS</option>
                                  </select>
                                </div>
                              </div>
                              {tunnels.length > 1 && (
                                <div>
                                  <label className="block text-[10px] text-slate-400 mb-0.5">
                                    所属隧道（切换后自动移入对应区块）
                                  </label>
                                  <select
                                    value={node.tunnelId}
                                    onChange={(e) =>
                                      onUpdateNode(node.id, { tunnelId: e.target.value })
                                    }
                                    className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                                  >
                                    {tunnels.map((t) => (
                                      <option key={t.id} value={t.id}>
                                        {t.name} ({getProviderMeta(t.provider).shortName})
                                      </option>
                                    ))}
                                  </select>
                                </div>
                              )}
                            </div>
                          )}
                        </div>
                      );
                    })
                  )}
                  {swimNodes.length > 0 && (
                    <button
                      type="button"
                      onClick={() => onAddNode(tun.id)}
                      className="opacity-0 group-hover/lcol:opacity-100 w-full py-1 rounded-lg border border-dashed border-slate-700/70 hover:border-sky-400/60 text-[11px] text-slate-400 hover:text-sky-300 transition"
                    >
                      + 添加端口到此隧道
                    </button>
                  )}
                </div>

                {/* CENTER: Tunnel Hub Card */}
                <div
                  ref={(el) => {
                    hubRefs.current[tun.id] = el;
                  }}
                  className={`group/hub w-full rounded-2xl border p-3.5 shadow-xl transition relative ${
                    tErr
                      ? 'bg-rose-950/35 border-rose-500/70'
                      : tRunning
                        ? 'bg-slate-900 border-emerald-500/50 shadow-emerald-950/30'
                        : tStarting
                          ? 'bg-slate-900 border-amber-400/60'
                          : 'bg-slate-900 border-slate-800 hover:border-slate-700'
                  }`}
                >
                  <div className="flex items-center justify-between gap-1 mb-1.5">
                    <span className={`text-[10px] font-semibold px-2 py-0.5 rounded-full border ${meta.badgeColor}`}>
                      {meta.shortName}
                    </span>
                    <div className="flex items-center gap-0.5">
                      <button
                        type="button"
                        onClick={() => onOpenEngineDrawer(tun.id)}
                        title="配置此隧道"
                        className="opacity-0 group-hover/hub:opacity-100 p-1 rounded-md text-slate-400 hover:text-sky-300 hover:bg-slate-800 transition"
                      >
                        <IconSliders />
                      </button>
                      <button
                        type="button"
                        disabled={tBusy}
                        onClick={() => onOpenGuideForTunnel(tun.id)}
                        title="向导切换引擎"
                        className="opacity-0 group-hover/hub:opacity-100 p-1 rounded-md text-slate-400 hover:text-sky-300 hover:bg-slate-800 transition disabled:opacity-20"
                      >
                        <IconCompass />
                      </button>
                      {tunnels.length > 1 && (
                        <button
                          type="button"
                          disabled={tBusy}
                          onClick={() => onRemoveTunnel(tun.id)}
                          title="删除此隧道"
                          className="opacity-0 group-hover/hub:opacity-100 p-1 rounded-md text-slate-500 hover:text-rose-400 hover:bg-slate-800 transition disabled:opacity-20"
                        >
                          <IconTrash />
                        </button>
                      )}
                    </div>
                  </div>

                  <div className="text-[13px] font-semibold text-slate-100 truncate">{tun.name}</div>
                  <div className="flex items-center justify-between gap-1 mt-0.5">
                    <span className="text-[10px] text-slate-400 truncate">
                      {getTunnelSubtitle(tun, binStatus)}
                    </span>
                    <span
                      className={`text-[10px] font-mono shrink-0 ${
                        tRunning
                          ? 'text-emerald-400'
                          : tStarting
                            ? 'text-amber-300'
                            : tErr
                              ? 'text-rose-400'
                              : 'text-slate-500'
                      }`}
                    >
                      {tRunning
                        ? formatDuration(ts?.startedAt || 0, now)
                        : tStarting
                          ? '连接中'
                          : tErr
                            ? '异常'
                            : '待命'}
                    </span>
                  </div>

                  {(tRunning || tStarting) && (ts?.tunBypassed || (ts?.reconnectCount ?? 0) > 0 || ts?.activeProtocol) && (
                    <div className="flex flex-wrap items-center gap-1 mt-1.5">
                      {ts?.activeProtocol && (
                        <span className="text-[9px] font-mono uppercase px-1.5 py-0.5 rounded bg-slate-800/90 border border-slate-700/70 text-slate-300">
                          {ts.activeProtocol}
                        </span>
                      )}
                      {ts?.tunBypassed && (
                        <span
                          title="已自动绕过本机代理 TUN 网卡直连 VPS，避免环路与延迟飙升"
                          className="text-[9px] px-1.5 py-0.5 rounded bg-sky-500/15 border border-sky-500/35 text-sky-300"
                        >
                          TUN 直连绕过
                        </span>
                      )}
                      {(ts?.reconnectCount ?? 0) > 0 && (
                        <span
                          title="发生网络波动时已触发自动指数退避重连（稳定在线 60 秒后自动清零）"
                          className="text-[9px] px-1.5 py-0.5 rounded bg-amber-500/15 border border-amber-500/35 text-amber-300"
                        >
                          自愈重连 ×{ts?.reconnectCount}
                        </span>
                      )}
                    </div>
                  )}

                  {isCF && binStatus && !binStatus.installed && (
                    <button
                      type="button"
                      disabled={downloading}
                      onClick={onDownloadCF}
                      className="mt-2 w-full py-1.5 rounded-lg bg-sky-500/20 hover:bg-sky-500/30 border border-sky-400/50 text-sky-200 text-[11px] font-medium transition disabled:opacity-50"
                    >
                      {downloading
                        ? `下载中 ${dlProgress?.percent ? `${Math.round(dlProgress.percent)}%` : '...'}`
                        : '⬇ 下载 cloudflared'}
                    </button>
                  )}

                  <button
                    type="button"
                    onClick={!tBusy && !ready ? () => onOpenEngineDrawer(tun.id) : () => onToggleTunnelByID(tun.id)}
                    className={`mt-2.5 w-full py-1.5 rounded-xl text-xs font-semibold transition flex items-center justify-center gap-1.5 ${
                      tBusy
                        ? 'bg-rose-500/90 hover:bg-rose-500 text-white'
                        : !ready
                          ? 'bg-amber-500/90 hover:bg-amber-400 text-slate-950'
                          : 'bg-emerald-500 hover:bg-emerald-400 text-slate-950'
                    }`}
                  >
                    {tBusy ? <IconStop /> : <IconPlay />}
                    <span>
                      {tRunning
                        ? swimNodes.length > 1
                          ? `停止 (${boundRunning}/${swimNodes.length})`
                          : '停止'
                        : tStarting
                          ? '取消'
                          : !ready
                            ? '去配置'
                            : '启动'}
                    </span>
                  </button>
                </div>

                {/* RIGHT: Remote Nodes belonging to this Tunnel */}
                <div className="space-y-2 min-w-0">
                  {swimNodes.length === 0 ? (
                    <div className="text-center text-[11px] text-slate-600 py-5">
                      添加本机端口后显示公网入口
                    </div>
                  ) : (
                    swimNodes.map(({ node, globalIdx }) => {
                      const color = LINE_PALETTE[globalIdx % LINE_PALETTE.length];
                      const ns = status.nodes?.[node.id];
                      const rawUrl = ns?.publicUrl || (tun.provider === 'cf-zt' ? node.publicHint : '');
                      const fullUrl = buildFullUrl(rawUrl, node.pathSuffix);
                      const nodeRunning = ns?.state === 'running' && Boolean(rawUrl);
                      const nodeBusy = ns?.state === 'running' || ns?.state === 'starting';

                      return (
                        <div
                          key={node.id}
                          ref={(el) => {
                            remoteRefs.current[node.id] = el;
                          }}
                          className={`group rounded-xl border border-l-[3px] px-3 py-2 transition shadow-sm ${color.accent} ${
                            !node.enabled && !nodeBusy
                              ? 'bg-slate-900/40 border-slate-800/70 opacity-50'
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
                                <div
                                  className={`flex items-center gap-1 transition-opacity ${
                                    copiedId === node.id || testingId === node.id
                                      ? 'opacity-100'
                                      : 'opacity-40 group-hover:opacity-100'
                                  }`}
                                >
                                  <button
                                    type="button"
                                    disabled={testingId === node.id}
                                    onClick={() =>
                                      handleTestPublic(node.id, fullUrl, tun, ns?.remotePort || node.remotePort)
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
                                      title="浏览器打开"
                                      className="p-1 rounded-md bg-slate-800 hover:bg-slate-700 text-sky-300 transition"
                                    >
                                      <IconExternal />
                                    </button>
                                  )}
                                </div>
                              </div>
                              <div className="text-[11px] font-mono text-slate-100 break-all bg-slate-950/70 rounded-lg px-2 py-1 border border-slate-800/90">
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
                                    <div className="text-slate-300 mt-0.5">
                                      {publicProbes[node.id].advice}
                                    </div>
                                  )}
                                </div>
                              )}
                            </div>
                          ) : (
                            <div className="space-y-1.5">
                              <div className="flex items-center justify-between gap-1">
                                <span className="text-[11px] text-slate-400 truncate font-mono">
                                  {tun.provider === 'cf-quick' && '*.trycloudflare.com'}
                                  {tun.provider === 'cf-zt' && 'CF Zero Trust'}
                                  {tun.provider === 'frp-https' &&
                                    (node.subdomain
                                      ? `${node.subdomain}.${tun.baseDomain || '域名'}`
                                      : `*.${tun.baseDomain || '域名'}`)}
                                  {tun.provider === 'frp-tcp' &&
                                    `${tun.serverAddr || 'VPS_IP'}:${node.remotePort || '自动'}`}
                                </span>
                                {ns?.state === 'starting' && (
                                  <span className="text-[10px] text-amber-300 shrink-0">连接中...</span>
                                )}
                              </div>
                              <div className="flex items-center gap-1.5">
                                {tun.provider === 'frp-https' && (
                                  <input
                                    type="text"
                                    disabled={nodeBusy}
                                    value={node.subdomain}
                                    onChange={(e) => onUpdateNode(node.id, { subdomain: e.target.value })}
                                    placeholder="子域(留空随机)"
                                    className="flex-1 min-w-0 rounded-md bg-slate-950/80 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none disabled:opacity-40"
                                  />
                                )}
                                {tun.provider === 'frp-tcp' && (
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
                                {tun.provider === 'cf-zt' && (
                                  <>
                                    <input
                                      type="text"
                                      value={node.publicHint}
                                      onChange={(e) =>
                                        onUpdateNode(node.id, { publicHint: e.target.value })
                                      }
                                      placeholder="填已绑定的公网域名"
                                      className="flex-1 min-w-0 rounded-md bg-slate-950/80 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                                    />
                                    <button
                                      type="button"
                                      onClick={() => backend.openUrl('https://one.dash.cloudflare.com/')}
                                      className="shrink-0 px-1.5 py-1 rounded-md bg-slate-800 hover:bg-slate-700 text-[10px] text-sky-300 transition"
                                    >
                                      配路由↗
                                    </button>
                                  </>
                                )}
                                {tun.provider !== 'frp-tcp' && (
                                  <input
                                    type="text"
                                    value={node.pathSuffix}
                                    onChange={(e) =>
                                      onUpdateNode(node.id, { pathSuffix: e.target.value })
                                    }
                                    placeholder="后缀 /mcp"
                                    className="w-24 shrink-0 rounded-md bg-slate-950/80 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                                  />
                                )}
                              </div>
                            </div>
                          )}
                        </div>
                      );
                    })
                  )}
                </div>
              </div>
            </div>
          );
        })}

        {/* Add New Parallel Tunnel Swimlane */}
        <div className="flex items-center justify-center gap-3 pt-1">
          <button
            type="button"
            onClick={onAddTunnel}
            className="px-4 py-1.5 rounded-xl border border-dashed border-slate-700/80 hover:border-amber-400/60 hover:bg-amber-500/5 text-xs text-slate-400 hover:text-amber-300 transition"
          >
            + 添加并行隧道区块
          </button>
          {tunnels.length > 1 && (
            <span className="text-[11px] text-slate-500">
              提示：按住本机节点可聚焦关联隧道，拖动节点到其他区块可快速切换隧道
            </span>
          )}
        </div>
      </div>
    </div>
  );
}
