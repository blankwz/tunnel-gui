import React, { useEffect, useRef, useState } from 'react';
import { AppConfig, CFProtocol, FRPProtocol, LogEntry } from '../types';
import { backend } from '../wailsBridge';

interface AdvancedDrawerProps {
  open: boolean;
  initialTab: 'settings' | 'logs';
  config: AppConfig;
  logs: LogEntry[];
  onChangeConfig: (next: AppConfig) => void;
  onClearLogs: () => void;
  onClose: () => void;
}

export default function AdvancedDrawer({
  open,
  initialTab,
  config,
  logs,
  onChangeConfig,
  onClearLogs,
  onClose,
}: AdvancedDrawerProps) {
  const [tab, setTab] = useState<'settings' | 'logs'>(initialTab);
  const [copiedLogs, setCopiedLogs] = useState(false);
  const logEndRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (open) setTab(initialTab);
  }, [open, initialTab]);

  useEffect(() => {
    if (open && tab === 'logs') {
      logEndRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
  }, [open, tab, logs.length]);

  if (!open) return null;

  const isCF = config.provider === 'cf-quick' || config.provider === 'cf-zt';

  const handleCopyLogs = async () => {
    const text = logs.map((l) => `[${l.timestamp}] [${l.stream}] ${l.line}`).join('\n');
    await backend.copyText(text);
    setCopiedLogs(true);
    setTimeout(() => setCopiedLogs(false), 1500);
  };

  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-slate-950/60 backdrop-blur-[2px]">
      <div className="w-full max-w-md h-full bg-slate-900 border-l border-slate-800 shadow-2xl flex flex-col">
        {/* Header + Tabs */}
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-slate-800">
          <div className="flex items-center gap-1 bg-slate-950 p-1 rounded-lg border border-slate-800">
            <button
              type="button"
              onClick={() => setTab('settings')}
              className={`px-3 py-1 rounded-md text-xs font-medium transition ${
                tab === 'settings'
                  ? 'bg-slate-800 text-slate-100'
                  : 'text-slate-400 hover:text-slate-200'
              }`}
            >
              高级设置
            </button>
            <button
              type="button"
              onClick={() => setTab('logs')}
              className={`px-3 py-1 rounded-md text-xs font-medium transition flex items-center gap-1.5 ${
                tab === 'logs'
                  ? 'bg-slate-800 text-slate-100'
                  : 'text-slate-400 hover:text-slate-200'
              }`}
            >
              实时日志
              {logs.length > 0 && (
                <span className="text-[10px] px-1.5 py-0.2 rounded-full bg-slate-700 text-slate-300">
                  {logs.length}
                </span>
              )}
            </button>
          </div>
          <button
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-slate-100"
          >
            ✕
          </button>
        </div>

        {/* Settings Tab */}
        {tab === 'settings' && (
          <div className="flex-1 overflow-y-auto px-5 py-4 space-y-4 text-xs">
            <div className="rounded-xl border border-slate-800 bg-slate-950/50 p-3.5 space-y-3">
              <div className="font-medium text-slate-200">传输协议</div>
              {isCF ? (
                <div className="space-y-2">
                  <div className="grid grid-cols-3 gap-2">
                    {(['http2', 'auto', 'quic'] as CFProtocol[]).map((p) => (
                      <button
                        key={p}
                        type="button"
                        onClick={() => onChangeConfig({ ...config, cfProtocol: p })}
                        className={`py-1.5 rounded-lg border text-xs uppercase transition ${
                          config.cfProtocol === p
                            ? 'bg-sky-500/20 border-sky-400/60 text-sky-200 font-medium'
                            : 'bg-slate-900 border-slate-800 text-slate-400'
                        }`}
                      >
                        {p === 'http2' ? 'HTTP/2 (推荐)' : p}
                      </button>
                    ))}
                  </div>
                  <div className="text-[11px] text-slate-400">
                    HTTP/2 走 TCP 443，避免 UDP/QUIC 丢包超时；若选 QUIC/Auto 连续超时将自动降级为 HTTP/2。
                  </div>
                </div>
              ) : (
                <div className="grid grid-cols-3 gap-2">
                  {(['tcp', 'quic', 'wss'] as FRPProtocol[]).map((p) => (
                    <button
                      key={p}
                      type="button"
                      onClick={() => onChangeConfig({ ...config, protocol: p })}
                      className={`py-1.5 rounded-lg border text-xs uppercase transition ${
                        config.protocol === p
                          ? 'bg-sky-500/20 border-sky-400/60 text-sky-200 font-medium'
                          : 'bg-slate-900 border-slate-800 text-slate-400'
                      }`}
                    >
                      {p}
                    </button>
                  ))}
                </div>
              )}
            </div>

            <div className="rounded-xl border border-slate-800 bg-slate-950/50 p-3.5 space-y-3">
              <div className="font-medium text-slate-200">兼容与连通性</div>

              <label className="flex items-center justify-between gap-3 cursor-pointer">
                <div>
                  <div className="text-slate-200">重写 Host 请求头</div>
                  <div className="text-[11px] text-slate-400">兼容 MCP / Vite / Next.js 防 DNS Rebinding</div>
                </div>
                <input
                  type="checkbox"
                  checked={config.rewriteHostHeader}
                  onChange={(e) =>
                    onChangeConfig({ ...config, rewriteHostHeader: e.target.checked })
                  }
                  className="h-4 w-4 accent-sky-500"
                />
              </label>

              <label className="flex items-center justify-between gap-3 cursor-pointer">
                <div>
                  <div className="text-slate-200">启动前本地端口预检</div>
                  <div className="text-[11px] text-slate-400">避免本地服务未启动时白等隧道超时</div>
                </div>
                <input
                  type="checkbox"
                  checked={config.precheckLocalPort}
                  onChange={(e) =>
                    onChangeConfig({ ...config, precheckLocalPort: e.target.checked })
                  }
                  className="h-4 w-4 accent-sky-500"
                />
              </label>

              {isCF ? (
                <>
                  <label className="flex items-center justify-between gap-3 cursor-pointer">
                    <div>
                      <div className="text-slate-200">跳过本地自签 TLS 证书校验</div>
                      <div className="text-[11px] text-slate-400">对应 cloudflared --no-tls-verify</div>
                    </div>
                    <input
                      type="checkbox"
                      checked={config.cfNoTlsVerify}
                      onChange={(e) =>
                        onChangeConfig({ ...config, cfNoTlsVerify: e.target.checked })
                      }
                      className="h-4 w-4 accent-sky-500"
                    />
                  </label>
                  <div>
                    <div className="text-slate-300 mb-1">额外 cloudflared CLI 参数（可选）</div>
                    <input
                      type="text"
                      value={config.cfExtraArgs}
                      onChange={(e) => onChangeConfig({ ...config, cfExtraArgs: e.target.value })}
                      placeholder="例如 --edge-ip-version 4"
                      className="w-full rounded-lg bg-slate-900 border border-slate-700/80 px-3 py-1.5 text-xs text-slate-100 font-mono focus:border-sky-400 focus:outline-none"
                    />
                  </div>
                </>
              ) : (
                <label className="flex items-center justify-between gap-3 cursor-pointer">
                  <div>
                    <div className="text-slate-200">启用 FRP 流量压缩</div>
                    <div className="text-[11px] text-slate-400">低带宽 VPS 推荐开启，略增 CPU 占用</div>
                  </div>
                  <input
                    type="checkbox"
                    checked={config.useCompression}
                    onChange={(e) =>
                      onChangeConfig({ ...config, useCompression: e.target.checked })
                    }
                    className="h-4 w-4 accent-sky-500"
                  />
                </label>
              )}
            </div>

            <div className="rounded-xl border border-slate-800 bg-slate-950/50 p-3.5 space-y-3">
              <div className="font-medium text-slate-200">系统行为</div>
              <label className="flex items-center justify-between gap-3 cursor-pointer">
                <span className="text-slate-200">关闭窗口时最小化到系统托盘</span>
                <input
                  type="checkbox"
                  checked={config.minimizeToTray}
                  onChange={(e) =>
                    onChangeConfig({ ...config, minimizeToTray: e.target.checked })
                  }
                  className="h-4 w-4 accent-sky-500"
                />
              </label>
              <label className="flex items-center justify-between gap-3 cursor-pointer">
                <span className="text-slate-200">开机自动启动（Windows）</span>
                <input
                  type="checkbox"
                  checked={config.autoStart}
                  onChange={(e) => onChangeConfig({ ...config, autoStart: e.target.checked })}
                  className="h-4 w-4 accent-sky-500"
                />
              </label>
            </div>
          </div>
        )}

        {/* Logs Tab */}
        {tab === 'logs' && (
          <div className="flex-1 flex flex-col min-h-0">
            <div className="flex items-center justify-between px-4 py-2 border-b border-slate-800/80 bg-slate-950/50">
              <span className="text-[11px] text-slate-400">保留最近 500 行（Token 已自动脱敏）</span>
              <div className="flex gap-2">
                <button
                  type="button"
                  onClick={handleCopyLogs}
                  className="text-[11px] px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                >
                  {copiedLogs ? '已复制' : '复制'}
                </button>
                <button
                  type="button"
                  onClick={onClearLogs}
                  className="text-[11px] px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-300"
                >
                  清空
                </button>
              </div>
            </div>
            <div className="flex-1 overflow-y-auto p-3 font-mono text-[11px] leading-relaxed space-y-1 bg-slate-950">
              {logs.length === 0 ? (
                <div className="text-slate-500 text-center py-10">暂无日志，启动隧道后将实时显示</div>
              ) : (
                logs.map((entry, idx) => (
                  <div key={idx} className="break-all">
                    <span className="text-slate-500 mr-1.5">{entry.timestamp}</span>
                    <span
                      className={`mr-1.5 ${
                        entry.stream === 'system'
                          ? 'text-sky-400'
                          : entry.stream === 'cloudflared'
                            ? 'text-amber-400'
                            : 'text-emerald-400'
                      }`}
                    >
                      [{entry.stream}]
                    </span>
                    <span className="text-slate-300">{entry.line}</span>
                  </div>
                ))
              )}
              <div ref={logEndRef} />
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
