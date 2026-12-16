import React, { useMemo, useState } from 'react';
import {
  AppConfig,
  BinaryStatus,
  getProviderMeta,
  LocalNode,
  LocalTargetStatus,
  PublicProbeResult,
  TargetScheme,
  TunnelProfile,
  TunnelStatus,
} from '../types';
import { backend } from '../wailsBridge';

interface PortCentricViewProps {
  config: AppConfig;
  status: TunnelStatus;
  localProbes: Record<string, LocalTargetStatus>;
  binStatus: BinaryStatus | null;
  onUpdateNode: (nodeId: string, patch: Partial<LocalNode>) => void;
  onUpdatePortGroup: (oldKey: string, patch: { host: string; port: number; name: string; scheme: TargetScheme }) => void;
  onAddNode: (tunnelId?: string) => void;
  onRemovePortGroup: (endpointKey: string) => void;
  onProbeNode: (node: LocalNode) => void;
  onTogglePortOnTunnel: (endpoint: { host: string; port: number; name: string; scheme: TargetScheme }, tunnelId: string) => void;
  onOpenEngineDrawer: (tunnelId: string) => void;
  onAddTunnel: () => void;
}

interface PortGroup {
  key: string;
  host: string;
  port: number;
  name: string;
  scheme: TargetScheme;
  primaryNode: LocalNode;
  byTunnel: Record<string, LocalNode>;
}

const ACCENTS = [
  'border-t-emerald-400/80',
  'border-t-sky-400/80',
  'border-t-violet-400/80',
  'border-t-amber-400/80',
  'border-t-pink-400/80',
  'border-t-teal-400/80',
];

function buildFullUrl(baseUrl: string, suffix: string): string {
  const cleanBase = baseUrl.trim().replace(/\/+$/, '');
  const cleanSuffix = suffix.trim();
  if (!cleanBase || !cleanSuffix) return cleanBase;
  if (cleanSuffix.startsWith('/') || cleanSuffix.startsWith('?') || cleanSuffix.startsWith('#')) {
    return `${cleanBase}${cleanSuffix}`;
  }
  return `${cleanBase}/${cleanSuffix}`;
}

function isTunnelReady(tun: TunnelProfile, binStatus: BinaryStatus | null): boolean {
  if (tun.provider === 'cf-quick') return Boolean(binStatus?.installed);
  if (tun.provider === 'cf-zt') return Boolean(binStatus?.installed && tun.cfToken.trim());
  if (tun.provider === 'frp-https') return Boolean(tun.serverAddr && tun.baseDomain && tun.token);
  return Boolean(tun.serverAddr && tun.token);
}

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
const IconSliders = () => (
  <svg className="w-3 h-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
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

export default function PortCentricView({
  config,
  status,
  localProbes,
  binStatus,
  onUpdateNode,
  onUpdatePortGroup,
  onAddNode,
  onRemovePortGroup,
  onProbeNode,
  onTogglePortOnTunnel,
  onOpenEngineDrawer,
  onAddTunnel,
}: PortCentricViewProps) {
  const [editingKey, setEditingKey] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [testingKey, setTestingKey] = useState<string | null>(null);
  const [publicProbes, setPublicProbes] = useState<Record<string, PublicProbeResult>>({});

  // Group LocalNodes by unique host:port so each local service is one clean card
  const groups = useMemo<PortGroup[]>(() => {
    const map = new Map<string, PortGroup>();
    for (const n of config.nodes) {
      const key = `${n.host}:${n.port}`;
      let g = map.get(key);
      if (!g) {
        g = {
          key,
          host: n.host,
          port: n.port,
          name: n.name,
          scheme: n.scheme,
          primaryNode: n,
          byTunnel: {},
        };
        map.set(key, g);
      }
      g.byTunnel[n.tunnelId] = n;
    }
    return Array.from(map.values());
  }, [config.nodes]);

  const handleCopy = async (k: string, url: string) => {
    if (!url) return;
    await backend.copyText(url);
    setCopiedKey(k);
    setTimeout(() => setCopiedKey((prev) => (prev === k ? null : prev)), 1500);
  };

  const handleTest = async (k: string, url: string, tun: TunnelProfile, remotePort: number) => {
    if (!url || testingKey === k) return;
    setTestingKey(k);
    try {
      const res = await backend.testPublicEndpoint(url, tun.provider, tun.serverAddr, remotePort);
      setPublicProbes((prev) => ({ ...prev, [k]: res }));
    } catch (err) {
      setPublicProbes((prev) => ({
        ...prev,
        [k]: { ok: false, statusCode: 0, latencyMs: 0, summary: String(err) },
      }));
    } finally {
      setTestingKey((prev) => (prev === k ? null : prev));
    }
  };

  return (
    <div className="flex-1 min-h-0 flex flex-col px-5 py-4 gap-3 overflow-hidden">
      {/* Subtle Top Action Bar */}
      <div className="shrink-0 flex items-center justify-between gap-2 px-0.5">
        <div className="text-[11px] text-slate-400">
          按本机端口聚合 · 每个端口可独立开启任意多条隧道出口，互不交叉
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={onAddTunnel}
            className="px-2.5 py-1 rounded-lg border border-slate-700/80 hover:border-amber-400/60 bg-slate-900 text-[11px] text-slate-300 hover:text-amber-300 transition"
          >
            + 新增隧道
          </button>
          <button
            type="button"
            onClick={() => onAddNode()}
            className="px-2.5 py-1 rounded-lg border border-slate-700/80 hover:border-sky-400/60 bg-slate-900 text-[11px] text-slate-300 hover:text-sky-300 transition"
          >
            + 新增端口
          </button>
        </div>
      </div>

      {/* Per-Port Multi-Tunnel Blocks */}
      <div className="flex-1 min-h-0 overflow-y-auto space-y-3.5 pr-0.5">
        {groups.map((g, gIdx) => {
          const probe = localProbes[g.primaryNode.id];
          const isEditing = editingKey === g.key;
          const anyRunningInGroup = Object.values(g.byTunnel).some((n) => {
            const st = status.nodes?.[n.id]?.state;
            return st === 'running' || st === 'starting';
          });
          const isCustomHost = g.host !== '127.0.0.1' && g.host !== 'localhost';

          return (
            <div
              key={g.key}
              className={`group/card rounded-2xl border border-slate-800 border-t-[3px] ${ACCENTS[gIdx % ACCENTS.length]} bg-slate-900/85 shadow-lg overflow-hidden`}
            >
              {/* Port Block Header */}
              <div className="px-4 py-2.5 border-b border-slate-800/80 bg-slate-950/40 flex items-center justify-between gap-3">
                <div className="flex items-center gap-2.5 min-w-0">
                  <button
                    type="button"
                    onClick={() => onProbeNode(g.primaryNode)}
                    title={
                      probe
                        ? probe.reachable
                          ? `本机端口在线 (${probe.latencyMs}ms) · 点击复检`
                          : '未检测到本地监听 · 点击复检'
                        : '点击检测本地端口'
                    }
                    className={`w-2.5 h-2.5 rounded-full shrink-0 ${
                      probe?.reachable
                        ? 'bg-emerald-400 shadow-[0_0_6px_rgba(52,211,153,0.7)]'
                        : 'bg-slate-600 hover:bg-slate-400'
                    }`}
                  />
                  <span className="text-base font-bold font-mono text-slate-50 shrink-0">
                    :{g.port}
                  </span>
                  <span className="text-[9px] uppercase px-1.5 py-0.5 rounded bg-slate-800 text-slate-400 border border-slate-700/60 shrink-0">
                    {g.scheme}
                  </span>
                  {g.name && (
                    <span className="text-xs font-medium text-slate-300 truncate">{g.name}</span>
                  )}
                  <span
                    className={`text-[11px] font-mono truncate ${
                      isCustomHost ? 'text-sky-300/80' : 'text-slate-500'
                    }`}
                  >
                    ({g.host})
                  </span>
                  {probe && !probe.reachable && (
                    <span
                      className={`text-[10px] shrink-0 ${
                        anyRunningInGroup
                          ? 'px-1.5 py-0.5 rounded bg-amber-500/20 border border-amber-500/40 text-amber-300 font-medium'
                          : 'text-amber-400/80'
                      }`}
                      title={
                        anyRunningInGroup
                          ? '隧道正常在线，但本机目标端口未监听（外部访问将返回 502）'
                          : '未检测到本地监听'
                      }
                    >
                      {anyRunningInGroup ? '⚠ 隧道在线·本机离线' : '未监听'}
                    </span>
                  )}
                </div>

                <div
                  className={`flex items-center gap-1 transition-opacity ${
                    isEditing ? 'opacity-100' : 'opacity-0 group-hover/card:opacity-100'
                  }`}
                >
                  <button
                    type="button"
                    disabled={anyRunningInGroup}
                    onClick={() => setEditingKey(isEditing ? null : g.key)}
                    title={anyRunningInGroup ? '请先停止此端口的隧道再编辑' : '编辑端口与地址'}
                    className={`p-1.5 rounded-lg border transition ${
                      isEditing
                        ? 'bg-sky-500/20 border-sky-400/60 text-sky-200'
                        : 'bg-slate-800/80 border-slate-700/70 text-slate-300 hover:bg-slate-800'
                    } ${anyRunningInGroup ? 'opacity-30 cursor-not-allowed' : ''}`}
                  >
                    <IconEdit />
                  </button>
                  {groups.length > 1 && (
                    <button
                      type="button"
                      disabled={anyRunningInGroup}
                      onClick={() => onRemovePortGroup(g.key)}
                      title="删除此端口区块"
                      className="p-1.5 rounded-lg bg-slate-800/60 hover:bg-rose-500/20 text-slate-400 hover:text-rose-300 disabled:opacity-30 transition"
                    >
                      <IconTrash />
                    </button>
                  )}
                </div>
              </div>

              {/* Inline Port Editor */}
              {isEditing && !anyRunningInGroup && (
                <div className="px-4 py-2.5 border-b border-slate-800/80 bg-slate-950/60 grid grid-cols-12 gap-2 items-end">
                  <div className="col-span-2">
                    <label className="block text-[10px] text-slate-400 mb-0.5">端口</label>
                    <input
                      type="number"
                      value={g.port}
                      onChange={(e) =>
                        onUpdatePortGroup(g.key, {
                          host: g.host,
                          port: Number(e.target.value) || 0,
                          name: g.name,
                          scheme: g.scheme,
                        })
                      }
                      className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 font-mono focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                  <div className="col-span-4">
                    <label className="block text-[10px] text-slate-400 mb-0.5">本机地址</label>
                    <input
                      type="text"
                      value={g.host}
                      onChange={(e) =>
                        onUpdatePortGroup(g.key, {
                          host: e.target.value,
                          port: g.port,
                          name: g.name,
                          scheme: g.scheme,
                        })
                      }
                      className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 font-mono focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                  <div className="col-span-4">
                    <label className="block text-[10px] text-slate-400 mb-0.5">备注</label>
                    <input
                      type="text"
                      value={g.name}
                      onChange={(e) =>
                        onUpdatePortGroup(g.key, {
                          host: g.host,
                          port: g.port,
                          name: e.target.value,
                          scheme: g.scheme,
                        })
                      }
                      className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                  <div className="col-span-2">
                    <label className="block text-[10px] text-slate-400 mb-0.5">协议</label>
                    <select
                      value={g.scheme}
                      onChange={(e) =>
                        onUpdatePortGroup(g.key, {
                          host: g.host,
                          port: g.port,
                          name: g.name,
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
              )}

              {/* All Available Tunnels Listed Cleanly Inside This Port Block */}
              <div className="divide-y divide-slate-800/60">
                {config.tunnels.map((tun) => {
                  const meta = getProviderMeta(tun.provider);
                  const boundNode = g.byTunnel[tun.id];
                  const rowKey = `${g.key}::${tun.id}`;
                  const ns = boundNode ? status.nodes?.[boundNode.id] : undefined;
                  const ts = status.tunnels?.[tun.id];
                  const isRunning =
                    tun.provider === 'cf-zt'
                      ? ts?.state === 'running'
                      : ns?.state === 'running';
                  const isStarting =
                    tun.provider === 'cf-zt'
                      ? ts?.state === 'starting'
                      : ns?.state === 'starting';
                  const isBusy = isRunning || isStarting;
                  const ready = isTunnelReady(tun, binStatus);

                  const rawUrl =
                    ns?.publicUrl || (tun.provider === 'cf-zt' ? boundNode?.publicHint ?? '' : '');
                  const fullUrl = buildFullUrl(rawUrl, boundNode?.pathSuffix ?? '');

                  return (
                    <div key={tun.id} className="group/row px-4 py-2.5 space-y-1.5">
                      <div className="flex items-center gap-3 min-w-0">
                        {/* Tunnel Badge + Name */}
                        <div className="flex items-center gap-2 shrink-0 w-44 min-w-0">
                          <span
                            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                              isRunning
                                ? 'bg-emerald-400'
                                : isStarting
                                  ? 'bg-amber-400 animate-pulse'
                                  : 'bg-slate-600'
                            }`}
                          />
                          <span className="text-xs font-medium text-slate-200 truncate">
                            {tun.name}
                          </span>
                          <span
                            className={`text-[9px] px-1.5 py-0.2 rounded-full border shrink-0 ${meta.badgeColor}`}
                          >
                            {meta.shortName}
                          </span>
                          <button
                            type="button"
                            onClick={() => onOpenEngineDrawer(tun.id)}
                            title="配置此隧道"
                            className="opacity-0 group-hover/row:opacity-100 p-0.5 text-slate-400 hover:text-sky-300 transition shrink-0"
                          >
                            <IconSliders />
                          </button>
                        </div>

                        {/* Middle: Live URL or Quick Config */}
                        <div className="flex-1 min-w-0 flex items-center gap-2">
                          <span className="text-xs text-slate-600 shrink-0">→</span>
                          {isRunning && fullUrl ? (
                            <span
                              className="text-xs font-mono text-slate-100 truncate select-text"
                              title={fullUrl}
                            >
                              {fullUrl}
                            </span>
                          ) : isStarting ? (
                            <span className="text-xs text-amber-300">连接中...</span>
                          ) : boundNode ? (
                            <div className="flex items-center gap-1.5 flex-1 min-w-0">
                              {tun.provider === 'frp-https' && (
                                <input
                                  type="text"
                                  value={boundNode.subdomain}
                                  onChange={(e) =>
                                    onUpdateNode(boundNode.id, { subdomain: e.target.value })
                                  }
                                  placeholder={`子域(留空随机).${tun.baseDomain || '域名'}`}
                                  className="flex-1 min-w-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                                />
                              )}
                              {tun.provider === 'frp-tcp' && (
                                <input
                                  type="number"
                                  value={boundNode.remotePort || ''}
                                  onChange={(e) =>
                                    onUpdateNode(boundNode.id, {
                                      remotePort: Number(e.target.value) || 0,
                                    })
                                  }
                                  placeholder="远程端口(0=自动)"
                                  className="flex-1 min-w-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                                />
                              )}
                              {tun.provider === 'cf-quick' && (
                                <span className="text-[11px] text-slate-500 font-mono truncate">
                                  点击右侧 ▶ 立即生成 https://*.trycloudflare.com
                                </span>
                              )}
                              {tun.provider === 'cf-zt' && (
                                <>
                                  <input
                                    type="text"
                                    value={boundNode.publicHint}
                                    onChange={(e) =>
                                      onUpdateNode(boundNode.id, { publicHint: e.target.value })
                                    }
                                    placeholder="填已绑定的公网域名"
                                    className="flex-1 min-w-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                                  />
                                  <button
                                    type="button"
                                    onClick={() => backend.openUrl('https://one.dash.cloudflare.com/')}
                                    className="shrink-0 px-1.5 py-1 rounded-md bg-slate-800 hover:bg-slate-700 text-[10px] text-sky-300"
                                  >
                                    配路由↗
                                  </button>
                                </>
                              )}
                              {tun.provider !== 'frp-tcp' && (
                                <input
                                  type="text"
                                  value={boundNode.pathSuffix}
                                  onChange={(e) =>
                                    onUpdateNode(boundNode.id, { pathSuffix: e.target.value })
                                  }
                                  placeholder="后缀 /mcp"
                                  className="w-24 shrink-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                                />
                              )}
                            </div>
                          ) : (
                            <span className="text-[11px] text-slate-500 truncate">
                              未开启此通道 · 点击右侧 ▶ 一键挂载并启动
                            </span>
                          )}
                        </div>

                        {/* Right: Test / Copy / Open + Independent Channel Toggle */}
                        <div className="flex items-center gap-1 shrink-0">
                          {isRunning && fullUrl && (
                            <div
                              className={`flex items-center gap-1 transition-opacity ${
                                copiedKey === rowKey || testingKey === rowKey
                                  ? 'opacity-100'
                                  : 'opacity-40 group-hover/row:opacity-100'
                              }`}
                            >
                              <button
                                type="button"
                                disabled={testingKey === rowKey}
                                onClick={() =>
                                  handleTest(
                                    rowKey,
                                    fullUrl,
                                    tun,
                                    ns?.remotePort || boundNode?.remotePort || 0,
                                  )
                                }
                                title="测试公网连通性"
                                className={`p-1.5 rounded-lg transition ${
                                  testingKey === rowKey
                                    ? 'bg-amber-500/20 text-amber-300 animate-pulse'
                                    : 'bg-slate-800 hover:bg-slate-700 text-amber-300'
                                }`}
                              >
                                <IconPulse />
                              </button>
                              <button
                                type="button"
                                onClick={() => handleCopy(rowKey, fullUrl)}
                                title={copiedKey === rowKey ? '已复制' : '复制公网地址'}
                                className={`p-1.5 rounded-lg transition ${
                                  copiedKey === rowKey
                                    ? 'bg-emerald-500 text-slate-950'
                                    : 'bg-slate-800 hover:bg-slate-700 text-slate-200'
                                }`}
                              >
                                {copiedKey === rowKey ? <IconCheck /> : <IconCopy />}
                              </button>
                              {(fullUrl.startsWith('http://') || fullUrl.startsWith('https://')) && (
                                <button
                                  type="button"
                                  onClick={() => backend.openUrl(fullUrl)}
                                  title="浏览器打开"
                                  className="p-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-sky-300 transition"
                                >
                                  <IconExternal />
                                </button>
                              )}
                            </div>
                          )}

                          <button
                            type="button"
                            onClick={() =>
                              !isBusy && !ready
                                ? onOpenEngineDrawer(tun.id)
                                : onTogglePortOnTunnel(
                                    {
                                      host: g.host,
                                      port: g.port,
                                      name: g.name,
                                      scheme: g.scheme,
                                    },
                                    tun.id,
                                  )
                            }
                            title={isBusy ? '停止此通道' : ready ? '开启此通道' : '先配置此隧道'}
                            className={`p-1.5 rounded-lg border transition ${
                              isBusy
                                ? 'bg-rose-500/15 border-rose-500/40 text-rose-300 hover:bg-rose-500/25'
                                : ready
                                  ? 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300 hover:bg-emerald-500/25'
                                  : 'bg-amber-500/15 border-amber-500/40 text-amber-300'
                            }`}
                          >
                            {isBusy ? <IconStop /> : <IconPlay />}
                          </button>
                        </div>
                      </div>

                      {publicProbes[rowKey] && (
                        <div
                          className={`rounded-lg px-2.5 py-1.5 text-[11px] border leading-relaxed ${
                            publicProbes[rowKey].ok
                              ? 'bg-emerald-950/40 border-emerald-500/30 text-emerald-300'
                              : 'bg-rose-950/40 border-rose-500/35 text-rose-200'
                          }`}
                        >
                          <div className="font-medium">{publicProbes[rowKey].summary}</div>
                          {publicProbes[rowKey].advice && (
                            <div className="text-slate-300 mt-0.5 text-[10px]">
                              {publicProbes[rowKey].advice}
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
