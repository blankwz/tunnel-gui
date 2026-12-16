import React, { useState } from 'react';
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

interface RouteListViewProps {
  config: AppConfig;
  status: TunnelStatus;
  localProbes: Record<string, LocalTargetStatus>;
  binStatus: BinaryStatus | null;
  downloading: boolean;
  dlProgress: DownloadProgress | null;
  onUpdateNode: (nodeId: string, patch: Partial<LocalNode>) => void;
  onAddNode: () => void;
  onRemoveNode: (nodeId: string) => void;
  onProbeNode: (node: LocalNode) => void;
  onToggleTunnelByID: (tunnelId: string) => void;
  onToggleNodeTunnel: (nodeId: string) => void;
  onOpenEngineDrawer: (tunnelId: string) => void;
  onAddTunnel: () => void;
  onRemoveTunnel: (tunnelId: string) => void;
  onDownloadCF: () => void;
}

const LINE_PALETTE = [
  { dot: 'bg-emerald-400', accent: 'border-l-emerald-400/80' },
  { dot: 'bg-sky-400', accent: 'border-l-sky-400/80' },
  { dot: 'bg-violet-400', accent: 'border-l-violet-400/80' },
  { dot: 'bg-amber-400', accent: 'border-l-amber-400/80' },
  { dot: 'bg-pink-400', accent: 'border-l-pink-400/80' },
  { dot: 'bg-teal-400', accent: 'border-l-teal-400/80' },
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

export default function RouteListView({
  config,
  status,
  localProbes,
  binStatus,
  downloading,
  dlProgress,
  onUpdateNode,
  onAddNode,
  onRemoveNode,
  onProbeNode,
  onToggleTunnelByID,
  onToggleNodeTunnel,
  onOpenEngineDrawer,
  onAddTunnel,
  onRemoveTunnel,
  onDownloadCF,
}: RouteListViewProps) {
  const [editingId, setEditingId] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [publicProbes, setPublicProbes] = useState<Record<string, PublicProbeResult>>({});

  const tunnels = config.tunnels.length > 0 ? config.tunnels : [];
  const findTunnel = (id: string) => tunnels.find((t) => t.id === id) ?? tunnels[0];
  const anyNeedsCF = tunnels.some((t) => t.provider === 'cf-quick' || t.provider === 'cf-zt');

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

  return (
    <div className="flex-1 min-h-0 flex flex-col px-5 py-4 gap-3 overflow-hidden">
      {/* Multi-Tunnel Pill Strip */}
      <div className="shrink-0 rounded-xl border border-slate-800 bg-slate-900/90 px-3 py-2 flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 overflow-x-auto min-w-0 py-0.5">
          {tunnels.map((tun) => {
            const meta = getProviderMeta(tun.provider);
            const ts = status.tunnels?.[tun.id];
            const tRunning = ts?.state === 'running';
            const tStarting = ts?.state === 'starting';
            const tBusy = tRunning || tStarting;
            const ready = isTunnelReady(tun, binStatus);

            return (
              <div
                key={tun.id}
                className={`group/pill shrink-0 flex items-center gap-1.5 pl-2.5 pr-1.5 py-1 rounded-lg border text-xs transition ${
                  tRunning
                    ? 'bg-emerald-950/30 border-emerald-500/40 text-slate-100'
                    : tStarting
                      ? 'bg-amber-950/30 border-amber-500/40 text-slate-100'
                      : 'bg-slate-950/70 border-slate-800 text-slate-300'
                }`}
              >
                <span
                  className={`w-1.5 h-1.5 rounded-full ${
                    tRunning
                      ? 'bg-emerald-400'
                      : tStarting
                        ? 'bg-amber-400 animate-pulse'
                        : 'bg-slate-600'
                  }`}
                />
                <span className="font-medium max-w-[110px] truncate" title={tun.name}>
                  {tun.name}
                </span>
                <span className={`text-[9px] px-1.5 py-0.2 rounded-full border ${meta.badgeColor}`}>
                  {meta.shortName}
                </span>
                {tBusy && ts?.tunBypassed && (
                  <span
                    title="已绕过本机代理 TUN 网卡直连 VPS"
                    className="text-[9px] px-1 py-0.2 rounded bg-sky-500/15 border border-sky-500/35 text-sky-300"
                  >
                    TUN直连
                  </span>
                )}
                {tBusy && (ts?.reconnectCount ?? 0) > 0 && (
                  <span
                    title="已自动指数退避重连"
                    className="text-[9px] px-1 py-0.2 rounded bg-amber-500/15 border border-amber-500/35 text-amber-300"
                  >
                    重连×{ts?.reconnectCount}
                  </span>
                )}

                <button
                  type="button"
                  onClick={() => onOpenEngineDrawer(tun.id)}
                  title="配置此隧道"
                  className="opacity-30 group-hover/pill:opacity-100 p-1 rounded text-slate-400 hover:text-sky-300 transition"
                >
                  <IconSliders />
                </button>
                {tunnels.length > 1 && !tBusy && (
                  <button
                    type="button"
                    onClick={() => onRemoveTunnel(tun.id)}
                    title="删除此隧道"
                    className="opacity-0 group-hover/pill:opacity-100 p-0.5 rounded text-slate-500 hover:text-rose-400 transition text-[10px]"
                  >
                    ✕
                  </button>
                )}
                <button
                  type="button"
                  onClick={!tBusy && !ready ? () => onOpenEngineDrawer(tun.id) : () => onToggleTunnelByID(tun.id)}
                  title={tBusy ? '停止此隧道' : ready ? '启动此隧道' : '先配置此隧道'}
                  className={`p-1 rounded-md transition ${
                    tBusy
                      ? 'bg-rose-500/20 text-rose-300 hover:bg-rose-500/35'
                      : ready
                        ? 'bg-emerald-500/20 text-emerald-300 hover:bg-emerald-500/35'
                        : 'bg-amber-500/20 text-amber-300'
                  }`}
                >
                  {tBusy ? <IconStop /> : <IconPlay />}
                </button>
              </div>
            );
          })}

          <button
            type="button"
            onClick={onAddTunnel}
            className="shrink-0 px-2 py-1 rounded-lg border border-dashed border-slate-700 hover:border-amber-400/60 text-[11px] text-slate-400 hover:text-amber-300 transition"
          >
            + 隧道
          </button>
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          {anyNeedsCF && binStatus && !binStatus.installed && (
            <button
              type="button"
              disabled={downloading}
              onClick={onDownloadCF}
              className="px-2 py-1 rounded-lg bg-sky-500/20 hover:bg-sky-500/30 border border-sky-400/50 text-sky-200 text-[11px] font-medium transition disabled:opacity-50"
            >
              {downloading
                ? `${dlProgress?.percent ? `${Math.round(dlProgress.percent)}%` : '...'}`
                : '⬇ CF'}
            </button>
          )}
          <button
            type="button"
            onClick={onAddNode}
            title="添加本机端口"
            className="px-2.5 py-1.5 rounded-lg border border-slate-700/80 hover:border-sky-400/60 bg-slate-950/60 hover:bg-sky-500/10 text-xs text-slate-300 hover:text-sky-200 transition"
          >
            + 端口
          </button>
        </div>
      </div>

      {/* High-density Route List */}
      <div className="flex-1 min-h-0 overflow-y-auto space-y-2 pr-0.5">
        {config.nodes.map((node, idx) => {
          const color = LINE_PALETTE[idx % LINE_PALETTE.length];
          const tun = findTunnel(node.tunnelId);
          const provider = tun?.provider ?? 'cf-quick';
          const tunReady = tun ? isTunnelReady(tun, binStatus) : false;
          const supportsPerNode = provider !== 'cf-zt';
          const probe = localProbes[node.id];
          const ns = status.nodes?.[node.id];
          const nodeRunning = ns?.state === 'running';
          const nodeStarting = ns?.state === 'starting';
          const nodeBusy = nodeRunning || nodeStarting;
          const isEditing = editingId === node.id;

          const rawUrl = ns?.publicUrl || (provider === 'cf-zt' ? node.publicHint : '');
          const fullUrl = buildFullUrl(rawUrl, node.pathSuffix);
          const isCustomHost = node.host !== '127.0.0.1' && node.host !== 'localhost';

          return (
            <div
              key={node.id}
              className={`group rounded-xl border border-l-[3px] transition ${color.accent} ${
                !node.enabled && !nodeBusy
                  ? 'bg-slate-900/40 border-slate-800/60 opacity-55'
                  : ns?.state === 'error'
                    ? 'bg-rose-950/25 border-rose-500/50'
                    : nodeRunning
                      ? 'bg-slate-900/95 border-slate-700/80'
                      : 'bg-slate-900/80 border-slate-800 hover:border-slate-700'
              }`}
            >
              <div className="px-3.5 py-2.5 flex items-center gap-3 min-w-0">
                {/* Left: Port Hero + scheme + tunnel tag */}
                <div className="flex items-center gap-2 shrink-0 w-48 min-w-0">
                  <button
                    type="button"
                    onClick={() => onProbeNode(node)}
                    title={
                      probe
                        ? probe.reachable
                          ? `本机端口在线 (${probe.latencyMs}ms)`
                          : '未检测到本地监听 · 点击复检'
                        : '点击检测本地端口'
                    }
                    className={`w-2 h-2 rounded-full shrink-0 ${
                      nodeRunning
                        ? `${color.dot} shadow-[0_0_6px_rgba(255,255,255,0.4)]`
                        : probe?.reachable
                          ? `${color.dot} opacity-70`
                          : 'bg-slate-600'
                    }`}
                  />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[15px] font-bold font-mono text-slate-50 shrink-0">
                        :{node.port}
                      </span>
                      <span className="text-[9px] uppercase leading-none px-1 py-0.5 rounded bg-slate-800 text-slate-400 border border-slate-700/60 shrink-0">
                        {node.scheme}
                      </span>
                      {node.name && (
                        <span className="text-[11px] text-slate-400 truncate">{node.name}</span>
                      )}
                    </div>
                    <div className="flex items-center gap-1.5 mt-0.5">
                      <span
                        className={`text-[10px] font-mono truncate ${
                          isCustomHost ? 'text-sky-300/80' : 'text-slate-500'
                        }`}
                      >
                        {node.host}
                      </span>
                      {tunnels.length > 1 && tun && (
                        <span className="text-[9px] px-1 rounded bg-slate-800/90 text-slate-300 truncate max-w-[78px]">
                          {tun.name}
                        </span>
                      )}
                    </div>
                  </div>
                </div>

                {/* Middle: Arrow + Remote Public URL / Inline target */}
                <div className="flex-1 min-w-0 flex items-center gap-2">
                  <span className="text-xs text-slate-600 shrink-0">→</span>
                  {nodeRunning && fullUrl ? (
                    <div
                      className="text-xs font-mono text-slate-100 truncate select-text"
                      title={fullUrl}
                    >
                      {fullUrl}
                    </div>
                  ) : nodeStarting ? (
                    <span className="text-xs text-amber-300">正在建立连接并分配公网入口...</span>
                  ) : (
                    <div className="flex items-center gap-1.5 flex-1 min-w-0">
                      {provider === 'frp-https' && (
                        <input
                          type="text"
                          value={node.subdomain}
                          onChange={(e) => onUpdateNode(node.id, { subdomain: e.target.value })}
                          placeholder={`子域(留空随机).${tun?.baseDomain || '域名'}`}
                          className="flex-1 min-w-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                        />
                      )}
                      {provider === 'frp-tcp' && (
                        <input
                          type="number"
                          value={node.remotePort || ''}
                          onChange={(e) =>
                            onUpdateNode(node.id, { remotePort: Number(e.target.value) || 0 })
                          }
                          placeholder={`${tun?.serverAddr || 'VPS_IP'}:远程端口(0=自动)`}
                          className="flex-1 min-w-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                        />
                      )}
                      {provider === 'cf-quick' && (
                        <span className="text-[11px] font-mono text-slate-500 truncate">
                          启动后自动生成 https://*.trycloudflare.com
                        </span>
                      )}
                      {provider === 'cf-zt' && (
                        <>
                          <input
                            type="text"
                            value={node.publicHint}
                            onChange={(e) => onUpdateNode(node.id, { publicHint: e.target.value })}
                            placeholder="填已绑定的公网域名"
                            className="flex-1 min-w-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                          />
                          <button
                            type="button"
                            onClick={() => backend.openUrl('https://one.dash.cloudflare.com/')}
                            title="前往 Cloudflare 控制台添加或修改内网路由"
                            className="shrink-0 px-2 py-1 rounded-md bg-slate-800 hover:bg-slate-700 text-[10px] text-sky-300 transition"
                          >
                            配路由↗
                          </button>
                        </>
                      )}
                      {provider !== 'frp-tcp' && (
                        <input
                          type="text"
                          value={node.pathSuffix}
                          onChange={(e) => onUpdateNode(node.id, { pathSuffix: e.target.value })}
                          placeholder="后缀 /mcp"
                          className="w-24 shrink-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                        />
                      )}
                    </div>
                  )}
                </div>

                {/* Right: Test, Copy, Open, Edit, Delete, Per-line Play/Stop */}
                <div className="flex items-center gap-1 shrink-0">
                  {nodeRunning && fullUrl && (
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
                          tun &&
                          handleTestPublic(node.id, fullUrl, tun, ns?.remotePort || node.remotePort)
                        }
                        title="测试公网连通性"
                        className={`p-1.5 rounded-lg transition ${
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
                        className={`p-1.5 rounded-lg transition ${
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
                          className="p-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-sky-300 transition"
                        >
                          <IconExternal />
                        </button>
                      )}
                    </div>
                  )}

                  <div
                    className={`flex items-center gap-1 transition-opacity ${
                      isEditing ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'
                    }`}
                  >
                    <button
                      type="button"
                      disabled={nodeBusy}
                      onClick={() => setEditingId(isEditing ? null : node.id)}
                      title="编辑端口、地址与所属隧道"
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

                  {supportsPerNode && (
                    <button
                      type="button"
                      onClick={() =>
                        !nodeBusy && !tunReady && tun
                          ? onOpenEngineDrawer(tun.id)
                          : onToggleNodeTunnel(node.id)
                      }
                      title={nodeBusy ? '停止此线路' : '启动此线路'}
                      className={`p-1.5 rounded-lg border transition ${
                        nodeBusy
                          ? 'bg-rose-500/15 border-rose-500/40 text-rose-300 hover:bg-rose-500/25'
                          : 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300 hover:bg-emerald-500/25'
                      }`}
                    >
                      {nodeBusy ? <IconStop /> : <IconPlay />}
                    </button>
                  )}
                </div>
              </div>

              {publicProbes[node.id] && (
                <div className="px-3.5 pb-2.5">
                  <div
                    className={`rounded-lg px-2.5 py-1.5 text-[11px] border leading-relaxed ${
                      publicProbes[node.id].ok
                        ? 'bg-emerald-950/40 border-emerald-500/30 text-emerald-300'
                        : 'bg-rose-950/40 border-rose-500/35 text-rose-200'
                    }`}
                  >
                    <div className="font-medium">{publicProbes[node.id].summary}</div>
                    {publicProbes[node.id].advice && (
                      <div className="text-slate-300 mt-0.5 text-[10px]">
                        {publicProbes[node.id].advice}
                      </div>
                    )}
                  </div>
                </div>
              )}

              {isEditing && !nodeBusy && (
                <div className="px-3.5 pb-3 pt-2.5 border-t border-slate-800/80 bg-slate-950/50 rounded-b-xl grid grid-cols-12 gap-2 items-end">
                  <div className="col-span-2">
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
                  <div className="col-span-3">
                    <label className="block text-[10px] text-slate-400 mb-0.5">本机地址</label>
                    <input
                      type="text"
                      value={node.host}
                      onChange={(e) => onUpdateNode(node.id, { host: e.target.value })}
                      placeholder="127.0.0.1"
                      className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 font-mono focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                  <div className="col-span-2">
                    <label className="block text-[10px] text-slate-400 mb-0.5">备注</label>
                    <input
                      type="text"
                      value={node.name}
                      onChange={(e) => onUpdateNode(node.id, { name: e.target.value })}
                      placeholder="MCP"
                      className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                  <div className="col-span-2">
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
                  <div className="col-span-3">
                    <label className="block text-[10px] text-slate-400 mb-0.5">所属隧道</label>
                    <select
                      value={node.tunnelId}
                      onChange={(e) => onUpdateNode(node.id, { tunnelId: e.target.value })}
                      className="w-full rounded-md bg-slate-950 border border-slate-700 px-1.5 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    >
                      {tunnels.map((t) => (
                        <option key={t.id} value={t.id}>
                          {t.name}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}
