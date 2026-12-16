import React, { useMemo, useState } from 'react';
import { PROVIDER_LIST, TunnelProvider } from '../types';

interface GuideModalProps {
  open: boolean;
  currentProvider: TunnelProvider;
  onSelect: (provider: TunnelProvider, openEngineConfig: boolean) => void;
  onClose: () => void;
}

export default function GuideModal({
  open,
  currentProvider,
  onSelect,
  onClose,
}: GuideModalProps) {
  const [hasDomain, setHasDomain] = useState<boolean>(
    currentProvider === 'cf-zt' || currentProvider === 'frp-https',
  );
  const [hasVPS, setHasVPS] = useState<boolean>(
    currentProvider === 'frp-https' || currentProvider === 'frp-tcp',
  );

  const recommended = useMemo<TunnelProvider>(() => {
    if (!hasDomain && !hasVPS) return 'cf-quick';
    if (hasDomain && !hasVPS) return 'cf-zt';
    if (hasDomain && hasVPS) return 'frp-https';
    return 'frp-tcp';
  }, [hasDomain, hasVPS]);

  if (!open) return null;

  return (
    <div
      onClick={onClose}
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/75 backdrop-blur-sm p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-2xl rounded-2xl border border-slate-700/70 bg-slate-900 shadow-2xl overflow-hidden"
      >
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-800">
          <div>
            <h2 className="text-base font-semibold text-slate-100">选择你的打洞隧道方式</h2>
            <p className="text-xs text-slate-400 mt-0.5">
              回答两个简单问题自动匹配最佳方案，或直接点击下方任意引擎跳过引导
            </p>
          </div>
          <button
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-slate-200 transition"
            title="关闭"
          >
            ✕
          </button>
        </div>

        {/* 2-Question Quick Guide */}
        <div className="px-5 pt-4 pb-3 grid grid-cols-2 gap-3">
          <div className="rounded-xl border border-slate-800 bg-slate-950/60 p-3.5">
            <div className="text-xs font-medium text-slate-300 mb-2.5">1. 你有自己的域名吗？</div>
            <div className="grid grid-cols-2 gap-2">
              <button
                type="button"
                onClick={() => setHasDomain(false)}
                className={`rounded-lg py-2 text-xs font-medium border transition ${
                  !hasDomain
                    ? 'bg-sky-500/20 border-sky-400/60 text-sky-200'
                    : 'bg-slate-900 border-slate-700/70 text-slate-400 hover:text-slate-200'
                }`}
              >
                没有域名
              </button>
              <button
                type="button"
                onClick={() => setHasDomain(true)}
                className={`rounded-lg py-2 text-xs font-medium border transition ${
                  hasDomain
                    ? 'bg-sky-500/20 border-sky-400/60 text-sky-200'
                    : 'bg-slate-900 border-slate-700/70 text-slate-400 hover:text-slate-200'
                }`}
              >
                我有域名
              </button>
            </div>
          </div>

          <div className="rounded-xl border border-slate-800 bg-slate-950/60 p-3.5">
            <div className="text-xs font-medium text-slate-300 mb-2.5">2. 你有公网 VPS 服务器吗？</div>
            <div className="grid grid-cols-2 gap-2">
              <button
                type="button"
                onClick={() => setHasVPS(false)}
                className={`rounded-lg py-2 text-xs font-medium border transition ${
                  !hasVPS
                    ? 'bg-sky-500/20 border-sky-400/60 text-sky-200'
                    : 'bg-slate-900 border-slate-700/70 text-slate-400 hover:text-slate-200'
                }`}
              >
                没有 VPS
              </button>
              <button
                type="button"
                onClick={() => setHasVPS(true)}
                className={`rounded-lg py-2 text-xs font-medium border transition ${
                  hasVPS
                    ? 'bg-sky-500/20 border-sky-400/60 text-sky-200'
                    : 'bg-slate-900 border-slate-700/70 text-slate-400 hover:text-slate-200'
                }`}
              >
                我有 VPS
              </button>
            </div>
          </div>
        </div>

        {/* 2x2 Engine Cards (clickable directly to skip guide) */}
        <div className="px-5 pb-4">
          <div className="flex items-center justify-between mb-2">
            <span className="text-[11px] uppercase tracking-wider text-slate-400">
              推荐方案已高亮 · 也可直接点选任意引擎
            </span>
            <span className="text-[11px] text-slate-500">架构已预留 SSH / Tailscale 等扩展口</span>
          </div>

          <div className="grid grid-cols-2 gap-2.5">
            {PROVIDER_LIST.map((p) => {
              const isRec = p.id === recommended;
              return (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => onSelect(p.id, p.id !== 'cf-quick')}
                  className={`text-left rounded-xl p-3.5 border transition relative ${
                    isRec
                      ? 'bg-emerald-500/10 border-emerald-400/70 ring-1 ring-emerald-400/40'
                      : 'bg-slate-950/50 border-slate-800 hover:border-slate-600'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className={`text-[11px] font-medium px-2 py-0.5 rounded-full border ${p.badgeColor}`}>
                      {p.shortName}
                    </span>
                    {isRec && (
                      <span className="text-[10px] font-semibold px-2 py-0.5 rounded-full bg-emerald-500/20 text-emerald-300 border border-emerald-500/40">
                        为你推荐
                      </span>
                    )}
                  </div>
                  <div className="mt-2 text-sm font-semibold text-slate-100">{p.name}</div>
                  <div className="mt-1 text-xs text-slate-400 leading-relaxed">{p.tagline}</div>
                </button>
              );
            })}
          </div>
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between px-5 py-3 bg-slate-950/70 border-t border-slate-800">
          <button
            type="button"
            onClick={onClose}
            className="text-xs text-slate-400 hover:text-slate-200 transition"
          >
            暂不切换，返回画布
          </button>
          <button
            type="button"
            onClick={() => onSelect(recommended, recommended !== 'cf-quick')}
            className="px-4 py-2 rounded-lg bg-emerald-500 hover:bg-emerald-400 text-slate-950 text-xs font-semibold transition"
          >
            使用推荐方案并继续 →
          </button>
        </div>
      </div>
    </div>
  );
}
