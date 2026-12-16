import React, { useState } from 'react';
import {
  AppConfig,
  BinaryStatus,
  CFProtocol,
  DownloadProgress,
  FRPProtocol,
  PROVIDER_LIST,
  TunnelProfile,
  TunnelProvider,
  VPSHealthResult,
} from '../types';
import { backend } from '../wailsBridge';

interface EngineDrawerProps {
  open: boolean;
  tunnel: TunnelProfile | null;
  config: AppConfig;
  isRunning: boolean;
  binStatus: BinaryStatus | null;
  downloading: boolean;
  dlProgress: DownloadProgress | null;
  onUpdateTunnel: (tunnelId: string, patch: Partial<TunnelProfile>) => void;
  onDownloadCF: () => void;
  onOpenVPSDeploy: () => void;
  onOpenZTTutorial: () => void;
  onClose: () => void;
}

function extractCFToken(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed || !/\s/.test(trimmed)) return trimmed.replace(/^["']|["']$/g, '');
  const parts = trimmed.split(/\s+/);
  for (let i = 0; i < parts.length; i++) {
    const clean = parts[i].replace(/^["']|["']$/g, '');
    if (clean.startsWith('eyJ') && clean.length > 20) return clean;
    if ((clean === '--token' || clean === 'install') && i + 1 < parts.length) {
      const next = parts[i + 1].replace(/^["']|["']$/g, '');
      if (next && !next.startsWith('-')) return next;
    }
  }
  return trimmed;
}

export default function EngineDrawer({
  open,
  tunnel,
  config,
  isRunning,
  binStatus,
  downloading,
  dlProgress,
  onUpdateTunnel,
  onDownloadCF,
  onOpenVPSDeploy,
  onOpenZTTutorial,
  onClose,
}: EngineDrawerProps) {
  const [connInput, setConnInput] = useState('');
  const [connMsg, setConnMsg] = useState('');
  const [testingVPS, setTestingVPS] = useState(false);
  const [vpsHealth, setVpsHealth] = useState<VPSHealthResult | null>(null);

  if (!open || !tunnel) return null;

  const isCF = tunnel.provider === 'cf-quick' || tunnel.provider === 'cf-zt';
  const isFRP = tunnel.provider === 'frp-https' || tunnel.provider === 'frp-tcp';
  const frpProtos: FRPProtocol[] = tunnel.provider === 'frp-tcp' ? ['tcp', 'quic'] : ['tcp', 'wss', 'quic'];

  const handleSwitchProvider = (provider: TunnelProvider) => {
    if (isRunning) return;
    onUpdateTunnel(tunnel.id, { provider });
    setVpsHealth(null);
    setConnMsg('');
  };

  const handleImportConn = async () => {
    if (!connInput.trim()) return;
    try {
      const parsed = await backend.parseConnectionInput(connInput);
      onUpdateTunnel(tunnel.id, {
        serverAddr: parsed.serverAddr || tunnel.serverAddr,
        serverPort: parsed.serverPort || tunnel.serverPort || 7000,
        baseDomain: parsed.baseDomain || tunnel.baseDomain,
        token: parsed.token || tunnel.token,
        protocol: (parsed.protocol as FRPProtocol) || tunnel.protocol,
      });
      setConnInput('');
      setConnMsg('已自动解析并填充 VPS 连接参数！');
    } catch (err) {
      setConnMsg(`解析失败: ${String(err)}`);
    }
  };

  const handleTestVPS = async () => {
    setTestingVPS(true);
    setVpsHealth(null);
    try {
      const testCfg: AppConfig = {
        ...config,
        serverAddr: tunnel.serverAddr,
        serverPort: tunnel.serverPort,
        baseDomain: tunnel.baseDomain,
        token: tunnel.token,
        protocol: tunnel.protocol,
        tunnels: [tunnel],
      };
      const res = await backend.testVPSConnection(testCfg);
      setVpsHealth(res);
    } catch (err) {
      setVpsHealth({
        ok: false,
        tcpReady: false,
        authReady: false,
        dnsReady: false,
        summary: String(err),
        dnsMessage: '',
      });
    } finally {
      setTestingVPS(false);
    }
  };

  return (
    <div
      onClick={onClose}
      className="fixed inset-0 z-40 flex justify-end bg-slate-950/60 backdrop-blur-[2px]"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md h-full bg-slate-900 border-l border-slate-800 shadow-2xl flex flex-col"
      >
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-800">
          <div>
            <h3 className="text-sm font-semibold text-slate-100">配置隧道节点</h3>
            <p className="text-[11px] text-slate-400 mt-0.5">
              支持多隧道并行运行，每个隧道独立保存名称、引擎与凭证
            </p>
          </div>
          <button
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-slate-100"
          >
            ✕
          </button>
        </div>

        <div className="flex-1 overflow-y-auto px-5 py-4 space-y-4">
          {/* Tunnel Name */}
          <div>
            <label className="block text-[11px] font-medium text-slate-400 mb-1">隧道名称</label>
            <input
              type="text"
              value={tunnel.name}
              onChange={(e) => onUpdateTunnel(tunnel.id, { name: e.target.value })}
              placeholder="例如：香港 VPS / 公司内网 / CF 临时"
              className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
            />
          </div>

          {/* Engine Direct Switcher */}
          <div>
            <label className="block text-[11px] font-medium text-slate-400 mb-1.5">
              隧道引擎 {isRunning && <span className="text-amber-400">（运行中请先停止此隧道）</span>}
            </label>
            <div className="grid grid-cols-2 gap-2">
              {PROVIDER_LIST.map((p) => {
                const active = tunnel.provider === p.id;
                return (
                  <button
                    key={p.id}
                    type="button"
                    disabled={isRunning}
                    onClick={() => handleSwitchProvider(p.id)}
                    className={`rounded-xl px-3 py-2 text-left border transition ${
                      active
                        ? 'bg-sky-500/15 border-sky-400/70 text-slate-100'
                        : 'bg-slate-950/50 border-slate-800 text-slate-400 hover:border-slate-700 hover:text-slate-200'
                    } ${isRunning ? 'opacity-60 cursor-not-allowed' : ''}`}
                  >
                    <div className="text-xs font-semibold">{p.shortName}</div>
                    <div className="text-[10px] text-slate-400 mt-0.5 line-clamp-1">{p.name}</div>
                  </button>
                );
              })}
            </div>
          </div>

          {/* Per-tunnel Transport Protocol */}
          <div>
            <label className="block text-[11px] font-medium text-slate-400 mb-1.5">传输协议</label>
            {isCF ? (
              <div className="grid grid-cols-3 gap-2">
                {(['http2', 'auto', 'quic'] as CFProtocol[]).map((p) => (
                  <button
                    key={p}
                    type="button"
                    onClick={() => onUpdateTunnel(tunnel.id, { cfProtocol: p })}
                    className={`py-1.5 rounded-lg border text-xs uppercase transition ${
                      tunnel.cfProtocol === p
                        ? 'bg-sky-500/20 border-sky-400/60 text-sky-200 font-medium'
                        : 'bg-slate-950/60 border-slate-800 text-slate-400'
                    }`}
                  >
                    {p === 'http2' ? 'HTTP/2 (推荐)' : p}
                  </button>
                ))}
              </div>
            ) : (
              <div className={`grid gap-2 ${frpProtos.length === 2 ? 'grid-cols-2' : 'grid-cols-3'}`}>
                {frpProtos.map((p) => (
                  <button
                    key={p}
                    type="button"
                    onClick={() => onUpdateTunnel(tunnel.id, { protocol: p })}
                    className={`py-1.5 rounded-lg border text-xs uppercase transition ${
                      tunnel.protocol === p
                        ? 'bg-sky-500/20 border-sky-400/60 text-sky-200 font-medium'
                        : 'bg-slate-950/60 border-slate-800 text-slate-400'
                    }`}
                  >
                    {p === 'tcp' ? 'TCP (推荐)' : p === 'wss' ? 'WSS (443)' : 'QUIC (UDP)'}
                  </button>
                ))}
              </div>
            )}
          </div>

          {/* Cloudflare Section */}
          {isCF && (
            <div className="space-y-3.5">
              <div className="rounded-xl border border-slate-800 bg-slate-950/60 p-3">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="text-xs font-medium text-slate-200">cloudflared 核心组件</div>
                    <div className="text-[11px] text-slate-400 mt-0.5">
                      {binStatus?.installed ? `已就绪 · ${binStatus.path}` : '未检测到组件，点击一键下载'}
                    </div>
                  </div>
                  {binStatus?.installed ? (
                    <span className="text-[11px] px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-300 border border-emerald-500/30 shrink-0">
                      已安装
                    </span>
                  ) : (
                    <button
                      type="button"
                      disabled={downloading}
                      onClick={onDownloadCF}
                      className="px-3 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-400 text-slate-950 text-xs font-semibold disabled:opacity-50 shrink-0"
                    >
                      {downloading ? '下载中...' : '一键下载'}
                    </button>
                  )}
                </div>

                {downloading && dlProgress && (
                  <div className="mt-2">
                    <div className="h-1.5 w-full rounded-full bg-slate-800 overflow-hidden">
                      <div
                        className="h-full bg-sky-400 transition-all"
                        style={{ width: `${Math.min(100, Math.max(5, dlProgress.percent || 10))}%` }}
                      />
                    </div>
                    <div className="text-[10px] text-slate-400 mt-1">{dlProgress.message}</div>
                  </div>
                )}
              </div>

              {tunnel.provider === 'cf-quick' ? (
                <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/5 p-3 text-xs text-emerald-200/90 leading-relaxed">
                  <strong>零配置模式已就绪！</strong>
                  <p className="text-slate-300 mt-1 text-[11px]">
                    绑定到此隧道的每个本机端口都会自动生成独立的{' '}
                    <code className="text-emerald-300">https://*.trycloudflare.com</code> 地址。
                  </p>
                </div>
              ) : (
                <div className="space-y-3">
                  <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 p-3 flex items-center justify-between gap-3">
                    <div>
                      <div className="text-xs font-semibold text-amber-200">第一次用 Zero Trust？</div>
                      <div className="text-[11px] text-slate-300 mt-0.5">
                        支持置顶窗口，浮在浏览器上方一步步对照操作
                      </div>
                    </div>
                    <button
                      type="button"
                      onClick={onOpenZTTutorial}
                      className="shrink-0 px-3 py-1.5 rounded-lg bg-amber-500 hover:bg-amber-400 text-slate-950 text-xs font-semibold transition"
                    >
                      📖 保姆级教程
                    </button>
                  </div>

                  <div>
                    <div className="flex items-center justify-between mb-1.5">
                      <label className="text-xs font-medium text-slate-200">
                        Zero Trust Tunnel Token
                      </label>
                      <button
                        type="button"
                        onClick={() => backend.openUrl('https://one.dash.cloudflare.com/')}
                        className="text-[11px] text-sky-400 hover:text-sky-300"
                      >
                        打开 CF 控制台 ↗
                      </button>
                    </div>
                    <textarea
                      rows={3}
                      value={tunnel.cfToken}
                      onChange={(e) =>
                        onUpdateTunnel(tunnel.id, { cfToken: extractCFToken(e.target.value) })
                      }
                      placeholder="粘贴 eyJ... Token，或整条 cloudflared service install 命令"
                      className="w-full rounded-xl bg-slate-950 border border-slate-700/80 px-3 py-2 text-xs text-slate-100 placeholder:text-slate-500 focus:border-sky-400 focus:outline-none font-mono"
                    />
                    <p className="text-[11px] text-slate-400 mt-1.5 leading-relaxed">
                      提示：Zero Trust 的内网路由在 CF 控制台管理；若更改本机端口或新增服务，需在 CF 控制台「路由」中同步修改或添加。
                    </p>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* FRP Section */}
          {isFRP && (
            <div className="space-y-3.5">
              {tunnel.provider === 'frp-https' ? (
                <div className="rounded-xl border border-sky-500/30 bg-sky-500/10 p-3 flex items-center justify-between gap-3">
                  <div>
                    <div className="text-xs font-semibold text-sky-200">还没部署 VPS 服务端？</div>
                    <div className="text-[11px] text-slate-300 mt-0.5">
                      内置纯 Go SSH 客户端，自动安装 frps + Caddy 自动 HTTPS
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={onOpenVPSDeploy}
                    className="shrink-0 px-3 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-400 text-slate-950 text-xs font-semibold transition"
                  >
                    一键部署 VPS
                  </button>
                </div>
              ) : (
                <div className="rounded-xl border border-indigo-500/30 bg-indigo-500/10 p-3 text-[11px] text-slate-300 leading-relaxed space-y-1">
                  <div className="text-xs font-semibold text-indigo-200">FRP · TCP 端口直连说明</div>
                  <div>
                    启动后生成完整地址 <code className="text-indigo-200">http://VPS_IP:远程端口</code>，可点地址旁「⚡」一键测试公网策略是否放通。
                  </div>
                </div>
              )}

              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1.5">
                  快速导入（粘贴 <code className="text-sky-300">sb-tunnel://...</code> 连接串）
                </label>
                <div className="flex gap-2">
                  <input
                    type="text"
                    value={connInput}
                    onChange={(e) => setConnInput(e.target.value)}
                    placeholder="sb-tunnel://token@host?domain=t.example.com"
                    className="flex-1 rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 placeholder:text-slate-500 focus:border-sky-400 focus:outline-none font-mono"
                  />
                  <button
                    type="button"
                    onClick={handleImportConn}
                    className="px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200 border border-slate-700"
                  >
                    导入
                  </button>
                </div>
                {connMsg && <div className="text-[11px] text-emerald-300 mt-1">{connMsg}</div>}
              </div>

              <div className="space-y-3 pt-1 border-t border-slate-800/80">
                <div className="grid grid-cols-3 gap-2.5">
                  <div className="col-span-2">
                    <label className="block text-[11px] text-slate-400 mb-1">VPS 地址 (IP 或域名)</label>
                    <input
                      type="text"
                      value={tunnel.serverAddr}
                      onChange={(e) => onUpdateTunnel(tunnel.id, { serverAddr: e.target.value })}
                      placeholder="如 1.2.3.4"
                      className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">FRP 端口</label>
                    <input
                      type="number"
                      value={tunnel.serverPort}
                      onChange={(e) =>
                        onUpdateTunnel(tunnel.id, { serverPort: Number(e.target.value) || 7000 })
                      }
                      className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                </div>

                {tunnel.provider === 'frp-https' && (
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      泛域名基础后缀（需已解析 <code className="text-slate-300">*.域名</code> 到 VPS）
                    </label>
                    <input
                      type="text"
                      value={tunnel.baseDomain}
                      onChange={(e) => onUpdateTunnel(tunnel.id, { baseDomain: e.target.value })}
                      placeholder="如 vps.example.com"
                      className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                )}

                <div>
                  <label className="block text-[11px] text-slate-400 mb-1">认证 Token</label>
                  <input
                    type="password"
                    value={tunnel.token}
                    onChange={(e) => onUpdateTunnel(tunnel.id, { token: e.target.value })}
                    placeholder="填写 VPS 上的 frps 认证 Token"
                    className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none font-mono"
                  />
                </div>

                {tunnel.provider === 'frp-https' && (
                  <div>
                    <button
                      type="button"
                      disabled={testingVPS}
                      onClick={handleTestVPS}
                      className="w-full py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-medium text-slate-200 border border-slate-700 transition disabled:opacity-50"
                    >
                      {testingVPS ? '正在检测 VPS 端口与 Token 握手...' : '测试 VPS 连通性与 DNS'}
                    </button>
                    {vpsHealth && (
                      <div
                        className={`mt-2 rounded-lg p-2.5 text-[11px] border ${
                          vpsHealth.ok
                            ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-200'
                            : 'bg-rose-500/10 border-rose-500/30 text-rose-200'
                        }`}
                      >
                        {vpsHealth.summary}
                      </div>
                    )}
                  </div>
                )}
              </div>
            </div>
          )}
        </div>

        <div className="px-5 py-3.5 border-t border-slate-800 bg-slate-950/60 flex justify-end">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 rounded-lg bg-emerald-500 hover:bg-emerald-400 text-slate-950 text-xs font-semibold transition"
          >
            完成配置，返回画布
          </button>
        </div>
      </div>
    </div>
  );
}
