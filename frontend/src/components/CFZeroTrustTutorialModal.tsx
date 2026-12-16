import React, { useEffect, useState } from 'react';
import { TunnelState } from '../types';
import { backend } from '../wailsBridge';

interface CFZeroTrustTutorialModalProps {
  open: boolean;
  cfToken: string;
  samplePort: number;
  tunnelState: TunnelState;
  onSaveToken: (token: string) => void;
  onConnectNow: (token: string) => Promise<void>;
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

export default function CFZeroTrustTutorialModal({
  open,
  cfToken,
  samplePort,
  tunnelState,
  onSaveToken,
  onConnectNow,
  onClose,
}: CFZeroTrustTutorialModalProps) {
  const [step, setStep] = useState(0);
  const [pinned, setPinned] = useState(false);
  const [tokenInput, setTokenInput] = useState(cfToken);
  const [connecting, setConnecting] = useState(false);
  const [connectErr, setConnectErr] = useState('');

  useEffect(() => {
    setTokenInput(cfToken);
  }, [cfToken, open]);

  useEffect(() => {
    if (!open && pinned) {
      setPinned(false);
      backend.setAlwaysOnTop(false).catch(() => {});
    }
  }, [open, pinned]);

  if (!open) return null;

  const togglePin = () => {
    const next = !pinned;
    setPinned(next);
    backend.setAlwaysOnTop(next).catch(() => {});
  };

  const handleClose = () => {
    if (pinned) {
      setPinned(false);
      backend.setAlwaysOnTop(false).catch(() => {});
    }
    onClose();
  };

  const handleConnect = async () => {
    if (!tokenInput.trim()) {
      setConnectErr('请先在上方粘贴 Token');
      return;
    }
    setConnectErr('');
    setConnecting(true);
    try {
      await onConnectNow(tokenInput.trim());
    } catch (err) {
      setConnectErr(String(err));
    } finally {
      setConnecting(false);
    }
  };

  const isConnected = tunnelState === 'running';

  const steps = [
    {
      title: '1. 准备域名并托管到 Cloudflare',
      desc: 'Zero Trust 免费固定域名需要你有一个已托管在 Cloudflare 的域名（免费套餐即可，自动签发 HTTPS 证书）。',
      bullets: [
        '登录 Cloudflare 控制台，确认你的域名状态为「活动 / Active」。',
        '如果还没有域名，可先在域名商购买并将 NS 指向 Cloudflare；不想折腾域名可直接改用免账号的「CF Quick」模式。',
      ],
      actionLabel: '打开 Cloudflare 控制台 ↗',
      actionUrl: 'https://dash.cloudflare.com/',
    },
    {
      title: '2. 创建一条 Cloudflare Tunnel',
      desc: '在 Cloudflare 后台新建一个 Cloudflared 隧道（首次进入 Zero Trust 选 Free 免费计划即可）：',
      bullets: [
        '左侧菜单点击：Networks（网络或联网）→ Tunnels（隧道）。（新版仪表板也可从 Protect & connect → Networking → Tunnels 进入）',
        '点击「Create a tunnel（创建隧道）」→ 选择「Cloudflared」→ 给隧道起个名字（如 my-mac）→ 点击保存。',
      ],
      actionLabel: '打开 Zero Trust 控制台 ↗',
      actionUrl: 'https://one.dash.cloudflare.com/',
    },
    {
      title: '3. 复制安装命令（含 Token）',
      desc: '创建成功后会进入「Install and run a connector」安装连接器页面：',
      bullets: [
        '页面中间会给出一条类似 cloudflared service install eyJhIjoi... 的命令。',
        '不需要在终端里手动跑！直接点页面上的「Copy（复制）」把整条命令复制下来，点下方「下一步」。',
      ],
    },
    {
      title: '4. 粘贴 Token 并立即连接（让网页检测到在线）',
      desc: '说明：这一步还不需要填域名——先用 Token 把本机和 Cloudflare 打通，网页上检测到连接器在线（Healthy）后，才能点继续去绑定域名！',
      isTokenStep: true,
    },
    {
      title: '5. 在后台添加路由（绑定公网域名 → 本机端口）',
      desc: '连接成功后，回到 Cloudflare 网页配置公网访问路由（新版界面路径）：',
      bullets: [
        '在 Tunnels 列表点选刚刚创建的 Tunnel → 点击「配置（Configure）」→ 切换到「路由（Routes）」标签页。',
        '点击「添加路由（Add route）」→ 选择「添加已发布应用程序（Published application）」。',
        '填写「子域名（Subdomain）」+ 选择「域名（Domain）」（例如 mcp + 你的域名 = https://mcp.你的域名）。',
        `在「Service URL（服务 URL）」直接填完整内网地址，例如 http://127.0.0.1:${samplePort || 8787}（端口不是固定的，按你实际本地服务填写；也支持局域网 IP 如 http://192.168.1.10:8080）。`,
        '点击「添加路由」保存即刻生效！之后如果修改内网地址/端口，或想暴露多个本地服务，只需随时回到这里修改或继续添加多条路由。',
      ],
      actionLabel: '去 Cloudflare 控制台配路由 ↗',
      actionUrl: 'https://one.dash.cloudflare.com/',
    },
  ];

  const cur = steps[step];

  return (
    <div
      onClick={handleClose}
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/75 backdrop-blur-sm p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-xl rounded-2xl border border-slate-700/80 bg-slate-900 shadow-2xl overflow-hidden flex flex-col"
      >
        {/* Header with OS-level Pin button */}
        <div className="px-5 py-3.5 border-b border-slate-800 flex items-center justify-between gap-3 bg-slate-950/60">
          <div>
            <h3 className="text-sm font-semibold text-slate-100">
              Cloudflare Zero Trust 保姆级配置教程
            </h3>
            <p className="text-[11px] text-slate-400 mt-0.5">
              点击右侧「置顶窗口」可浮在浏览器最前面，一步步对照点选
            </p>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <button
              type="button"
              onClick={togglePin}
              title={pinned ? '取消窗口置顶' : '将窗口置顶在浏览器上方，方便对照操作'}
              className={`px-2.5 py-1.5 rounded-lg text-xs font-medium border transition ${
                pinned
                  ? 'bg-amber-500/20 border-amber-400/70 text-amber-200'
                  : 'bg-slate-800 hover:bg-slate-700 border-slate-700 text-slate-300'
              }`}
            >
              {pinned ? '📌 已置顶' : '📌 置顶窗口'}
            </button>
            <button
              type="button"
              onClick={handleClose}
              className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-slate-100"
            >
              ✕
            </button>
          </div>
        </div>

        {/* Stepper Pills */}
        <div className="px-5 pt-3.5 pb-2 flex items-center gap-1.5 overflow-x-auto">
          {steps.map((_, idx) => (
            <button
              key={idx}
              type="button"
              onClick={() => setStep(idx)}
              className={`px-2.5 py-1 rounded-full text-[11px] font-medium border transition shrink-0 ${
                idx === step
                  ? 'bg-sky-500/20 border-sky-400/70 text-sky-200'
                  : idx < step
                    ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
                    : 'bg-slate-950/60 border-slate-800 text-slate-400 hover:text-slate-200'
              }`}
            >
              第 {idx + 1} 步
            </button>
          ))}
        </div>

        {/* Step Content */}
        <div className="px-5 py-4 space-y-3 min-h-[240px] max-h-[360px] overflow-y-auto">
          <div className="text-sm font-semibold text-slate-100">{cur.title}</div>
          <p className="text-xs text-slate-300 leading-relaxed">{cur.desc}</p>

          {cur.bullets && (
            <ul className="space-y-1.5 pt-0.5">
              {cur.bullets.map((b, i) => (
                <li
                  key={i}
                  className="text-xs text-slate-300 bg-slate-950/60 border border-slate-800/80 rounded-lg px-3 py-2 leading-relaxed"
                >
                  • {b}
                </li>
              ))}
            </ul>
          )}

          {cur.actionUrl && (
            <div className="pt-1">
              <button
                type="button"
                onClick={() => backend.openUrl(cur.actionUrl!)}
                className="px-3.5 py-2 rounded-lg bg-sky-500 hover:bg-sky-400 text-slate-950 text-xs font-semibold transition"
              >
                {cur.actionLabel}
              </button>
            </div>
          )}

          {cur.isTokenStep && (
            <div className="space-y-2.5 pt-1">
              <textarea
                rows={3}
                value={tokenInput}
                onChange={(e) => {
                  const extracted = extractCFToken(e.target.value);
                  setTokenInput(extracted);
                  onSaveToken(extracted);
                  setConnectErr('');
                }}
                placeholder="在这里直接粘贴整条 cloudflared service install eyJ... 命令（自动提取）"
                className="w-full rounded-xl bg-slate-950 border border-slate-700 px-3 py-2 text-xs text-slate-100 font-mono focus:border-sky-400 focus:outline-none"
              />

              <div className="flex items-center justify-between gap-2">
                <button
                  type="button"
                  disabled={connecting || !tokenInput.trim()}
                  onClick={handleConnect}
                  className={`px-4 py-2 rounded-lg text-xs font-semibold transition disabled:opacity-40 ${
                    isConnected
                      ? 'bg-emerald-500/20 border border-emerald-500/50 text-emerald-200'
                      : 'bg-emerald-500 hover:bg-emerald-400 text-slate-950'
                  }`}
                >
                  {isConnected
                    ? '✓ 已连接 Cloudflare 边缘节点（可去网页点继续）'
                    : connecting || tunnelState === 'starting'
                      ? '正在连接 Cloudflare...'
                      : '🚀 立即连接隧道（点亮网页继续按钮）'}
                </button>
              </div>

              {connectErr && (
                <div className="text-xs text-rose-300 bg-rose-950/40 border border-rose-500/30 rounded-lg px-3 py-2">
                  {connectErr}
                </div>
              )}
              {isConnected && (
                <div className="text-xs text-emerald-300 bg-emerald-950/30 border border-emerald-500/30 rounded-lg px-3 py-2">
                  隧道已在线！此时回到 Cloudflare 网页就能看到连接器已上线，接着点下方「下一步」绑定公网域名与本地端口。
                </div>
              )}
            </div>
          )}
        </div>

        {/* Footer Nav */}
        <div className="px-5 py-3 border-t border-slate-800 bg-slate-950/60 flex items-center justify-between">
          <button
            type="button"
            disabled={step === 0}
            onClick={() => setStep((s) => Math.max(0, s - 1))}
            className="px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200 disabled:opacity-30 transition"
          >
            ← 上一步
          </button>

          {step < steps.length - 1 ? (
            <button
              type="button"
              onClick={() => setStep((s) => Math.min(steps.length - 1, s + 1))}
              className="px-4 py-1.5 rounded-lg bg-sky-500 hover:bg-sky-400 text-slate-950 text-xs font-semibold transition"
            >
              下一步 →
            </button>
          ) : (
            <button
              type="button"
              onClick={handleClose}
              className="px-4 py-1.5 rounded-lg bg-emerald-500 hover:bg-emerald-400 text-slate-950 text-xs font-semibold transition"
            >
              全部完成，返回画布 ✓
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
