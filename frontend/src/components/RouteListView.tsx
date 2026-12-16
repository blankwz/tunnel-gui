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

export default function RouteListView({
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
}: RouteListViewProps) {
  const [editingId, setEditingId] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [testingId, setTestingId] = useState<string | null>(null);
  const [publicProbes, setPublicProbes] = useState<Record<string, PublicProbeResult>>({});

  const isRunning = status.state === 'running';
  const isStarting = status.state === 'starting';
  const isBusy = isRunning || isStarting;
  const meta = getProviderMeta(config.provider);
  const isCF = config.provider === 'cf-quick' || config.provider === 'cf-zt';
  const supportsPerNode = config.provider !== 'cf-zt';

  const runningCount = config.nodes.filter((n) => status.nodes?.[n.id]?.state === 'running').length;
  const enabledCount = config.nodes.filter((n) => n.enabled).length;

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
    return config.serverAddr ? `${config.serverAddr}:${config.serverPort} (TCP)` : '待配置 VPS';
  })();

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

  return (
    <div className="flex-1 min-h-0 flex flex-col px-5 py-4 gap-3 overflow-hidden">
      {/* Compact Engine Control Strip */}
      <div className="group/bar shrink-0 rounded-xl border border-slate-800 bg-slate-900/90 px-3.5 py-2.5 flex items-center justify-between gap-3">
        <div className="flex items-center gap-2.5 min-w-0">
          <span className={`text-[10px] font-semibold px-2 py-0.5 rounded-full border shrink-0 ${meta.badgeColor}`}>
            {meta.shortName}
          </span>
          <span className="text-xs text-slate-300 truncate">{engineSubtitle}</span>
          {isRunning && (
            <span className="text-[11px] font-mono text-emerald-400 shrink-0">{durationText}</span>
          )}

          {/* Hover-reveal engine config & guide icons */}
          <div className="flex items-center gap-0.5 opacity-0 group-hover/bar:opacity-100 transition-opacity shrink-0">
            <button
              type="button"
              onClick={onOpenEngineDrawer}
              title="配置隧道引擎"
              className="p-1 rounded-md text-slate-400 hover:text-sky-300 hover:bg-slate-800 transition"
            >
              <IconSliders />
            </button>
            <button
              type="button"
              disabled={isBusy}
              onClick={onOpenGuide}
              title="切换隧道向导"
              className="p-1 rounded-md text-slate-400 hover:text-sky-300 hover:bg-slate-800 transition disabled:opacity-30"
            >
              <IconCompass />
            </button>
          </div>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          {isCF && binStatus && !binStatus.installed && (
            <button
              type="button"
              disabled={downloading}
              onClick={onDownloadCF}
              className="px-2.5 py-1.5 rounded-lg bg-sky-500/20 hover:bg-sky-500/30 border border-sky-400/50 text-sky-200 text-xs font-medium transition disabled:opacity-50"
            >
              {downloading
                ? `下载中 ${dlProgress?.percent ? `${Math.round(dlProgress.percent)}%` : '...'}`
                : '⬇ 下载 cloudflared'}
            </button>
          )}

          <button
            type="button"
            onClick={!isBusy && !engineReady ? onOpenEngineDrawer : onToggleTunnel}
            className={`px-3 py-1.5 rounded-lg text-xs font-semibold transition flex items-center gap-1.5 ${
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
                  ? `停止全部 (${runningCount}/${config.nodes.length})`
                  : '停止'
                : isStarting
                  ? '取消'
                  : !engineReady
                    ? '先配置引擎'
                    : config.nodes.length > 1
                      ? `全部启动 (${enabledCount})`
                      : '启动'}
            </span>
          </button>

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
          const probe = localProbes[node.id];
          const ns = status.nodes?.[node.id];
          const nodeRunning = ns?.state === 'running';
          const nodeStarting = ns?.state === 'starting';
          const nodeBusy = nodeRunning || nodeStarting;
          const isEditing = editingId === node.id;

          const rawUrl = ns?.publicUrl || (config.provider === 'cf-zt' ? node.publicHint : '');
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
              {/* Single-row Route Summary */}
              <div className="px-3.5 py-2.5 flex items-center gap-3 min-w-0">
                {/* Left: Port Hero + tiny scheme + subordinate IP */}
                <div className="flex items-center gap-2 shrink-0 w-44 min-w-0">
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
                      {probe && !probe.reachable && (
                        <span className="text-[9px] text-amber-400/80 shrink-0">未监听</span>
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
                      {config.provider === 'frp-https' && (
                        <input
                          type="text"
                          value={node.subdomain}
                          onChange={(e) => onUpdateNode(node.id, { subdomain: e.target.value })}
                          placeholder={`子域(留空随机).${config.baseDomain || '域名'}`}
                          className="flex-1 min-w-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                        />
                      )}
                      {config.provider === 'frp-tcp' && (
                        <input
                          type="number"
                          value={node.remotePort || ''}
                          onChange={(e) =>
                            onUpdateNode(node.id, { remotePort: Number(e.target.value) || 0 })
                          }
                          placeholder={`${config.serverAddr || 'VPS_IP'}:远程端口(0=自动)`}
                          className="flex-1 min-w-0 rounded-md bg-slate-950/70 border border-slate-800 focus:border-sky-400 px-2 py-1 text-[11px] text-slate-200 placeholder:text-slate-600 font-mono focus:outline-none"
                        />
                      )}
                      {config.provider === 'cf-quick' && (
                        <span className="text-[11px] font-mono text-slate-500 truncate">
                          启动后自动生成 https://*.trycloudflare.com
                        </span>
                      )}
                      {config.provider === 'cf-zt' && (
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
                      {config.provider !== 'frp-tcp' && (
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

                {/* Right: Hover-reveal icon actions + per-line Play/Stop */}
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
                          handleTestPublic(node.id, fullUrl, ns?.remotePort || node.remotePort)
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
                      title="编辑端口与地址"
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
                        !nodeBusy && !engineReady
                          ? onOpenEngineDrawer()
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

              {/* Live Public Endpoint Probe Result */}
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
                      <div className="text-slate-300 mt-0.5 text-[10px]">{publicProbes[node.id].advice}</div>
                    )}
                  </div>
                </div>
              )}

              {/* Inline Expandable Editor */}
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
                  <div className="col-span-3">
                    <label className="block text-[10px] text-slate-400 mb-0.5">备注</label>
                    <input
                      type="text"
                      value={node.name}
                      onChange={(e) => onUpdateNode(node.id, { name: e.target.value })}
                      placeholder="如 MCP / Web"
                      className="w-full rounded-md bg-slate-950 border border-slate-700 px-2 py-1 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                  <div className="col-span-2">
                    <label className="block text-[10px] text-slate-400 mb-0.5">本地协议</label>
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
                  <div className="col-span-2 flex items-center justify-end pb-1">
                    <label className="flex items-center gap-1.5 text-[11px] text-slate-400 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={node.enabled}
                        onChange={(e) => onUpdateNode(node.id, { enabled: e.target.checked })}
                        className="h-3.5 w-3.5 accent-emerald-500"
                      />
                      <span>全部启动</span>
                    </label>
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
