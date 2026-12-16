import React, { useState } from 'react';
import {
  AppConfig,
  BinaryStatus,
  DownloadProgress,
  PROVIDER_LIST,
  TunnelProvider,
  VPSHealthResult,
} from '../types';
import { backend } from '../wailsBridge';

interface EngineDrawerProps {
  open: boolean;
  config: AppConfig;
  isRunning: boolean;
  binStatus: BinaryStatus | null;
  downloading: boolean;
  dlProgress: DownloadProgress | null;
  onChangeConfig: (next: AppConfig) => void;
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
  config,
  isRunning,
  binStatus,
  downloading,
  dlProgress,
  onChangeConfig,
  onDownloadCF,
  onOpenVPSDeploy,
  onOpenZTTutorial,
  onClose,
}: EngineDrawerProps) {
  const [connInput, setConnInput] = useState('');
  const [connMsg, setConnMsg] = useState('');
  const [testingVPS, setTestingVPS] = useState(false);
  const [vpsHealth, setVpsHealth] = useState<VPSHealthResult | null>(null);

  if (!open) return null;

  const isCF = config.provider === 'cf-quick' || config.provider === 'cf-zt';
  const isFRP = config.provider === 'frp-https' || config.provider === 'frp-tcp';

  const handleSwitchProvider = (provider: TunnelProvider) => {
    if (isRunning) return;
    onChangeConfig({ ...config, provider, hasGuided: true });
    setVpsHealth(null);
    setConnMsg('');
  };

  const handleImportConn = async () => {
    if (!connInput.trim()) return;
    try {
      const parsed = await backend.parseConnectionInput(connInput);
      const next: AppConfig = {
        ...config,
        serverAddr: parsed.serverAddr || config.serverAddr,
        serverPort: parsed.serverPort || config.serverPort || 7000,
        baseDomain: parsed.baseDomain || config.baseDomain,
        token: parsed.token || config.token,
        protocol: (parsed.protocol as AppConfig['protocol']) || config.protocol,
      };
      onChangeConfig(next);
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
      const res = await backend.testVPSConnection(config);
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
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-800">
          <div>
            <h3 className="text-sm font-semibold text-slate-100">配置隧道节点（一次配好）</h3>
            <p className="text-[11px] text-slate-400 mt-0.5">
              切换穿透引擎或填写最少必要凭证，其余参数已设最优默认值
            </p>
          </div>
          <button
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-slate-100"
          >
            ✕
          </button>
        </div>

        <div className="flex-1 overflow-y-auto px-5 py-4 space-y-5">
          {/* Engine Direct Switcher */}
          <div>
            <label className="block text-[11px] font-medium text-slate-400 mb-2">
              选择隧道引擎 {isRunning && <span className="text-amber-400">（运行中请先停止）</span>}
            </label>
            <div className="grid grid-cols-2 gap-2">
              {PROVIDER_LIST.map((p) => {
                const active = config.provider === p.id;
                return (
                  <button
                    key={p.id}
                    type="button"
                    disabled={isRunning}
                    onClick={() => handleSwitchProvider(p.id)}
                    className={`rounded-xl px-3 py-2.5 text-left border transition ${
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

          {/* Cloudflare Section */}
          {isCF && (
            <div className="space-y-4">
              {/* cloudflared binary status */}
              <div className="rounded-xl border border-slate-800 bg-slate-950/60 p-3.5">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="text-xs font-medium text-slate-200">cloudflared 核心组件</div>
                    <div className="text-[11px] text-slate-400 mt-0.5">
                      {binStatus?.installed
                        ? `已就绪 · ${binStatus.version || binStatus.source}`
                        : '未检测到本地组件，点击右侧一键下载'}
                    </div>
                  </div>
                  {binStatus?.installed ? (
                    <span className="text-[11px] px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-300 border border-emerald-500/30">
                      已安装
                    </span>
                  ) : (
                    <button
                      type="button"
                      disabled={downloading}
                      onClick={onDownloadCF}
                      className="px-3 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-400 text-slate-950 text-xs font-semibold disabled:opacity-50"
                    >
                      {downloading ? '下载中...' : '一键下载'}
                    </button>
                  )}
                </div>

                {downloading && dlProgress && (
                  <div className="mt-2.5">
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

              {config.provider === 'cf-quick' ? (
                <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/5 p-3.5 text-xs text-emerald-200/90 leading-relaxed">
                  <strong>零配置模式已就绪！</strong>
                  <p className="text-slate-300 mt-1 text-[11px]">
                    无需账号与域名。回到主画布添加任意本机端口后，点击中间「一键启动」，每个端口都会自动生成独立的{' '}
                    <code className="text-emerald-300">https://*.trycloudflare.com</code> 地址。
                  </p>
                </div>
              ) : (
                <div className="space-y-3">
                  {/* Beginner Tutorial Banner */}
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
                      value={config.cfToken}
                      onChange={(e) =>
                        onChangeConfig({
                          ...config,
                          cfToken: extractCFToken(e.target.value),
                        })
                      }
                      placeholder="粘贴 eyJ... Token，或直接粘贴整条 cloudflared service install eyJ... 命令（自动提取）"
                      className="w-full rounded-xl bg-slate-950 border border-slate-700/80 px-3 py-2 text-xs text-slate-100 placeholder:text-slate-500 focus:border-sky-400 focus:outline-none font-mono"
                    />
                    <p className="text-[11px] text-slate-400 mt-1.5 leading-relaxed">
                      提示：Zero Trust 模式下内网地址与端口路由在 Cloudflare 控制台管理；若更改本机端口或新增服务，需在 CF 控制台「路由」中同步修改或添加。
                    </p>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* FRP Section */}
          {isFRP && (
            <div className="space-y-4">
              {/* Quick Deploy Banner */}
              {config.provider === 'frp-https' ? (
                <div className="rounded-xl border border-sky-500/30 bg-sky-500/10 p-3.5 flex items-center justify-between gap-3">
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
                    启动后右侧会生成完整公网地址 <code className="text-indigo-200">http://VPS_IP:远程端口</code>，直接复制或浏览器打开即可访问。
                  </div>
                  <div className="text-slate-400">
                    注意：需确保云安全组放行对应的远程端口，且 VPS 上 <code className="text-slate-300">frps.toml</code> 的 <code className="text-slate-300">proxyBindAddr</code> 为 <code className="text-slate-300">0.0.0.0</code>（而非 127.0.0.1）。
                  </div>
                </div>
              )}

              {/* Quick Connection URI Paste */}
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

              {/* Manual VPS Fields */}
              <div className="space-y-3 pt-1 border-t border-slate-800/80">
                <div className="grid grid-cols-3 gap-2.5">
                  <div className="col-span-2">
                    <label className="block text-[11px] text-slate-400 mb-1">VPS 地址 (IP 或域名)</label>
                    <input
                      type="text"
                      value={config.serverAddr}
                      onChange={(e) => onChangeConfig({ ...config, serverAddr: e.target.value })}
                      placeholder="如 1.2.3.4 或 t.example.com"
                      className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">FRP 端口</label>
                    <input
                      type="number"
                      value={config.serverPort}
                      onChange={(e) =>
                        onChangeConfig({ ...config, serverPort: Number(e.target.value) || 7000 })
                      }
                      className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                </div>

                {config.provider === 'frp-https' && (
                  <div>
                    <label className="block text-[11px] text-slate-400 mb-1">
                      泛域名基础后缀（需已解析 <code className="text-slate-300">*.域名</code> 到 VPS）
                    </label>
                    <input
                      type="text"
                      value={config.baseDomain}
                      onChange={(e) => onChangeConfig({ ...config, baseDomain: e.target.value })}
                      placeholder="如 t.example.com"
                      className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                )}

                <div>
                  <label className="block text-[11px] text-slate-400 mb-1">认证 Token (frps auth.token)</label>
                  <input
                    type="password"
                    value={config.token}
                    onChange={(e) => onChangeConfig({ ...config, token: e.target.value })}
                    placeholder="填写 VPS 上的 frps 认证 Token"
                    className="w-full rounded-lg bg-slate-950 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 focus:border-sky-400 focus:outline-none font-mono"
                  />
                </div>

                {config.provider === 'frp-https' && (
                  <div className="pt-1">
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

        {/* Footer */}
        <div className="px-5 py-3.5 border-t border-slate-800 bg-slate-950/60 flex justify-end">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 rounded-lg bg-emerald-500 hover:bg-emerald-400 text-slate-950 text-xs font-semibold transition"
          >
            完成配置，返回拓扑画布
          </button>
        </div>
      </div>
    </div>
  );
}
