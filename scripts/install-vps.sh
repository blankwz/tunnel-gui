#!/usr/bin/env bash
# sb-tunnel-gui VPS 一键部署脚本 (frps + Caddy On-Demand HTTPS + sb-ask)
#
# 功能：在 Linux VPS 上自动安装配置：
#   1) frps (v0.61.1)       - 反向隧道服务端（TCP/QUIC/WebSocket + 仅回环监听的 vhostHTTP 与 Dashboard API）
#   2) sb-ask               - 轻量级 On-Demand TLS 域名校验器（仅允许已在线的 *.BASE_DOMAIN 子域名签发证书，防滥用）
#   3) Caddy                - 自动申请/续期 HTTPS 证书并反向代理至 frps（支持 SSE/WebSocket/HTTP2）
#   4) systemd 自启 + 防火墙放行 + 输出可直接粘贴进 sb-tunnel-gui 的 sb-tunnel:// 连接串
#
# 用法示例：
#   sudo bash install-vps.sh --domain t.example.com --token <强随机Token>
#   sudo bash install-vps.sh --domain t.example.com --frp-port 7000 --email you@example.com
#   sudo bash install-vps.sh --uninstall

set -euo pipefail
export PATH="/usr/local/bin:/usr/sbin:/sbin:${PATH}"

FRP_VERSION="${FRP_VERSION:-0.61.1}"
CADDY_VERSION="${CADDY_VERSION:-2.8.4}"

BASE_DOMAIN=""
SERVER_HOST=""
FRP_TOKEN=""
FRP_PORT="7000"
VHOST_PORT="18080"
DASH_PORT="17500"
ASK_PORT="18081"
ACME_EMAIL=""
UNINSTALL="0"

INSTALL_DIR="/opt/sb-tunnel"
CADDYFILE="/etc/caddy/Caddyfile"

say()  { printf '\033[1;32m[✓]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[!]\033[0m %s\n' "$*"; }
step() { printf '\n\033[1;36m[…]\033[0m %s\n' "$*"; }
die()  { printf '\033[1;31m[✗] %s\033[0m\n' "$*" >&2; exit 1; }
emit_marker() { [ "${SB_STRUCTURED_STEPS:-0}" = "1" ] && printf '@@SB_STEP:%s@@\n' "$1" || true; }

usage() {
  cat <<'EOF'
用法:
  sudo bash install-vps.sh --domain <基础域名> [选项]

选项:
  --domain <domain>       泛域名后缀，例如 t.example.com（必填，需提前配置 *.t.example.com A 记录指向本机 IP）
  --token <token>         frps 认证密钥（省略则自动生成 32 位随机强 Token）
  --frp-port <port>       frps 控制端口，默认 7000 (TCP + UDP)
  --vhost-port <port>     frps 本地 HTTP vhost 端口（仅绑定 127.0.0.1），默认 18080
  --dash-port <port>      frps 本地监控端口（仅绑定 127.0.0.1），默认 17500
  --ask-port <port>       Caddy on_demand_tls ask 校验端口（仅绑定 127.0.0.1），默认 18081
  --server-host <host>    生成连接串时使用的 VPS 地址（默认与 --domain 相同；若需直连 IP 可填公网 IP）
  --email <email>         ACME 证书通知邮箱（可选）
  --uninstall             卸载 sb-frps / sb-ask 并清理 /opt/sb-tunnel
  -h, --help              显示此帮助信息
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --domain)      BASE_DOMAIN="${2:-}"; shift 2 ;;
    --token)       FRP_TOKEN="${2:-}"; shift 2 ;;
    --frp-port)    FRP_PORT="${2:-}"; shift 2 ;;
    --vhost-port)  VHOST_PORT="${2:-}"; shift 2 ;;
    --dash-port)   DASH_PORT="${2:-}"; shift 2 ;;
    --ask-port)    ASK_PORT="${2:-}"; shift 2 ;;
    --server-host) SERVER_HOST="${2:-}"; shift 2 ;;
    --email)       ACME_EMAIL="${2:-}"; shift 2 ;;
    --uninstall)   UNINSTALL="1"; shift ;;
    -h|--help)     usage; exit 0 ;;
    *)             die "未知参数: $1（使用 --help 查看用法）" ;;
  esac
done

[ "$(id -u)" -eq 0 ] || die "请使用 root 权限运行（例如在命令前加 sudo）。"

if [ "$UNINSTALL" = "1" ]; then
  step "正在卸载 sb-tunnel 服务端组件..."
  systemctl disable --now sb-frps >/dev/null 2>&1 || true
  systemctl disable --now sb-ask >/dev/null 2>&1 || true
  rm -f /etc/systemd/system/sb-frps.service /etc/systemd/system/sb-ask.service
  systemctl daemon-reload >/dev/null 2>&1 || true
  rm -rf "$INSTALL_DIR"
  if [ -f "$CADDYFILE" ] && grep -q "sb-tunnel-gui managed" "$CADDYFILE" 2>/dev/null; then
    mv "$CADDYFILE" "${CADDYFILE}.removed.$(date +%Y%m%d%H%M%S)"
    systemctl reload caddy >/dev/null 2>&1 || true
  fi
  say "已卸载 sb-frps 与 sb-ask（Caddy 主程序保留；原 Caddyfile 已备份）。"
  exit 0
fi

# 交互兜底：若未传 --domain 且为终端交互，提示输入
if [ -z "$BASE_DOMAIN" ] && [ -t 0 ]; then
  printf '请输入隧道基础域名（例如 t.example.com）: '
  read -r BASE_DOMAIN
fi

BASE_DOMAIN="${BASE_DOMAIN#http://}"
BASE_DOMAIN="${BASE_DOMAIN#https://}"
BASE_DOMAIN="${BASE_DOMAIN%%/*}"
BASE_DOMAIN="$(printf '%s' "$BASE_DOMAIN" | tr '[:upper:]' '[:lower:]' | sed 's/\.$//')"

[ -n "$BASE_DOMAIN" ] || die "缺少 --domain 参数（例如：--domain t.example.com）。"
case "$BASE_DOMAIN" in
  *.* ) ;;
  * ) die "基础域名格式无效: $BASE_DOMAIN（应类似 t.example.com）" ;;
esac

if [ -z "$FRP_TOKEN" ]; then
  FRP_TOKEN="$(openssl rand -hex 16 2>/dev/null || head -c 16 /dev/urandom | od -An -tx1 | tr -d ' \n')"
fi
DASH_PASS="$(openssl rand -hex 12 2>/dev/null || head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"

if [ -z "$SERVER_HOST" ]; then
  SERVER_HOST="$BASE_DOMAIN"
fi

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64)  FARCH="amd64" ;;
  aarch64|arm64) FARCH="arm64" ;;
  *) die "不支持的 CPU 架构: $ARCH（仅支持 x86_64 / arm64）" ;;
esac

command -v systemctl >/dev/null 2>&1 || die "当前系统未检测到 systemd，暂不支持自动托管服务。"

GH_MIRRORS=(
  "https://github.com"
  "https://ghfast.top/https://github.com"
  "https://mirror.ghproxy.com/https://github.com"
)

download_with_mirrors() {
  local rel_path="$1"
  local out_file="$2"
  for m in "${GH_MIRRORS[@]}"; do
    echo "  尝试下载: ${m}/${rel_path}"
    if curl -fSL --connect-timeout 10 --max-time 120 -o "$out_file" "${m}/${rel_path}"; then
      return 0
    fi
  done
  return 1
}

# ── 1. 基础依赖检查与安装 ─────────────────────────────────────────
emit_marker "frps"
step "1/6 检查基础工具 (curl, tar, python3)"
install_pkg() {
  local pkgs=("$@")
  if command -v apt-get >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive apt-get update -qq
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "${pkgs[@]}"
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y -q "${pkgs[@]}"
  elif command -v yum >/dev/null 2>&1; then
    yum install -y -q "${pkgs[@]}"
  else
    die "请手动安装以下依赖后重试: ${pkgs[*]}"
  fi
}

NEED_PKGS=()
command -v curl >/dev/null 2>&1 || NEED_PKGS+=("curl")
command -v tar >/dev/null 2>&1 || NEED_PKGS+=("tar")
command -v python3 >/dev/null 2>&1 || NEED_PKGS+=("python3")
if [ "${#NEED_PKGS[@]}" -gt 0 ]; then
  install_pkg "${NEED_PKGS[@]}"
fi
say "基础依赖就绪"

# 检查 80 / 443 是否被其他进程占用
check_port_conflict() {
  local port="$1"
  if command -v ss >/dev/null 2>&1; then
    local line
    line="$(ss -ltnp 2>/dev/null | awk -v p=":${port}" '$4 ~ p"$" {print $0}' | head -n 1 || true)"
    if [ -n "$line" ] && ! printf '%s' "$line" | grep -qi "caddy"; then
      warn "检测到端口 ${port} 已被占用: $line"
      warn "若占用者为 nginx/apache，请先停止它们后再运行本脚本，否则 Caddy 无法绑定 ${port} 申请证书。"
    fi
  fi
}
check_port_conflict 80
check_port_conflict 443

# ── 2. 安装 frps ─────────────────────────────────────────────────
step "2/6 安装并配置 frps v${FRP_VERSION}"
mkdir -p "$INSTALL_DIR"
if [ ! -x "${INSTALL_DIR}/frps" ]; then
  TMP_FRP="$(mktemp -d)"
  TARBALL="frp_${FRP_VERSION}_linux_${FARCH}.tar.gz"
  download_with_mirrors "fatedier/frp/releases/download/v${FRP_VERSION}/${TARBALL}" "${TMP_FRP}/${TARBALL}" \
    || die "frps 下载失败，请检查 VPS 网络或手动放置 frps 到 ${INSTALL_DIR}/frps"
  tar -xzf "${TMP_FRP}/${TARBALL}" -C "$TMP_FRP"
  install -m 0755 "${TMP_FRP}/frp_${FRP_VERSION}_linux_${FARCH}/frps" "${INSTALL_DIR}/frps"
  rm -rf "$TMP_FRP"
fi

cat > "${INSTALL_DIR}/frps.toml" <<EOF
bindAddr = "0.0.0.0"
bindPort = ${FRP_PORT}
quicBindPort = ${FRP_PORT}
proxyBindAddr = "127.0.0.1"
vhostHTTPPort = ${VHOST_PORT}
subDomainHost = "${BASE_DOMAIN}"

auth.method = "token"
auth.token = "${FRP_TOKEN}"

webServer.addr = "127.0.0.1"
webServer.port = ${DASH_PORT}
webServer.user = "sbadmin"
webServer.password = "${DASH_PASS}"
EOF
chmod 600 "${INSTALL_DIR}/frps.toml"

cat > /etc/systemd/system/sb-frps.service <<EOF
[Unit]
Description=sb-tunnel frp server (frps)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${INSTALL_DIR}/frps -c ${INSTALL_DIR}/frps.toml
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now sb-frps >/dev/null 2>&1
systemctl restart sb-frps
say "frps 已安装并启动 (控制端口 ${FRP_PORT}, 本地 vhost 127.0.0.1:${VHOST_PORT})"

# ── 3. 安装 Caddy On-Demand TLS 域名校验器 (sb-ask) ───────────────
emit_marker "caddy"
step "3/6 部署 On-Demand TLS 域名校验器 (127.0.0.1:${ASK_PORT})"
cat > "${INSTALL_DIR}/ask_server.py" <<'PYEOF'
#!/usr/bin/env python3
import base64
import json
import os
import re
import socketserver
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

BASE_DOMAIN = os.environ["SB_BASE_DOMAIN"].strip().lower().rstrip(".")
DASH_URL = os.environ["SB_DASH_URL"].rstrip("/") + "/api/proxy/http"
DASH_USER = os.environ["SB_DASH_USER"]
DASH_PASS = os.environ["SB_DASH_PASS"]
ASK_PORT = int(os.environ.get("SB_ASK_PORT", "18081"))

LABEL_RE = re.compile(r"^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
AUTH_HEADER = "Basic " + base64.b64encode(f"{DASH_USER}:{DASH_PASS}".encode("utf-8")).decode("ascii")


def is_allowed_domain(domain: str) -> bool:
    domain = domain.strip().lower().rstrip(".")
    if not domain:
        return False
    if domain == BASE_DOMAIN:
        return True
    suffix = "." + BASE_DOMAIN
    if not domain.endswith(suffix):
        return False
    sub = domain[: -len(suffix)]
    if not LABEL_RE.match(sub):
        return False

    req = urllib.request.Request(DASH_URL, headers={"Authorization": AUTH_HEADER})
    try:
        with urllib.request.urlopen(req, timeout=2.0) as resp:
            if resp.status != 200:
                return False
            data = json.loads(resp.read().decode("utf-8"))
    except Exception:
        return False

    for p in data.get("proxies") or []:
        if p.get("status") != "online":
            continue
        conf = p.get("conf") or {}
        if str(conf.get("subdomain") or "").strip().lower() == sub:
            return True
        for cd in conf.get("customDomains") or []:
            if str(cd).strip().lower().rstrip(".") == domain:
                return True
    return False


class ThreadingHTTPServer(socketserver.ThreadingMixIn, HTTPServer):
    daemon_threads = True
    allow_reuse_address = True


class AskHandler(BaseHTTPRequestHandler):
    def do_GET(self):
        parsed = urllib.parse.urlparse(self.path)
        if parsed.path != "/ask":
            self.send_response(404)
            self.end_headers()
            return
        qs = urllib.parse.parse_qs(parsed.query)
        domain = (qs.get("domain") or [""])[0]
        if is_allowed_domain(domain):
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"ok")
        else:
            self.send_response(403)
            self.end_headers()
            self.wfile.write(b"forbidden")

    def log_message(self, format, *args):
        return


if __name__ == "__main__":
    server = ThreadingHTTPServer(("127.0.0.1", ASK_PORT), AskHandler)
    server.serve_forever()
PYEOF
chmod 700 "${INSTALL_DIR}/ask_server.py"

cat > "${INSTALL_DIR}/ask.env" <<EOF
SB_BASE_DOMAIN=${BASE_DOMAIN}
SB_DASH_URL=http://127.0.0.1:${DASH_PORT}
SB_DASH_USER=sbadmin
SB_DASH_PASS=${DASH_PASS}
SB_ASK_PORT=${ASK_PORT}
EOF
chmod 600 "${INSTALL_DIR}/ask.env"

cat > /etc/systemd/system/sb-ask.service <<EOF
[Unit]
Description=sb-tunnel Caddy on_demand_tls ask validator
After=sb-frps.service
Requires=sb-frps.service

[Service]
Type=simple
EnvironmentFile=${INSTALL_DIR}/ask.env
ExecStart=/usr/bin/env python3 ${INSTALL_DIR}/ask_server.py
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now sb-ask >/dev/null 2>&1
systemctl restart sb-ask
say "sb-ask 校验器运行中"

# ── 4. 安装并配置 Caddy (自动 HTTPS) ──────────────────────────────
step "4/6 安装并配置 Caddy (自动 On-Demand HTTPS)"
install_caddy_binary() {
  local tmp_cdy
  tmp_cdy="$(mktemp -d)"
  local tgz="caddy_${CADDY_VERSION}_linux_${FARCH}.tar.gz"
  download_with_mirrors "caddyserver/caddy/releases/download/v${CADDY_VERSION}/${tgz}" "${tmp_cdy}/${tgz}" \
    || die "Caddy 下载失败，请检查网络或手动安装 caddy"
  tar -xzf "${tmp_cdy}/${tgz}" -C "$tmp_cdy"
  install -m 0755 "${tmp_cdy}/caddy" /usr/local/bin/caddy
  rm -rf "$tmp_cdy"

  if ! id caddy >/dev/null 2>&1; then
    useradd --system --home /var/lib/caddy --create-home --shell /usr/sbin/nologin caddy 2>/dev/null || true
  fi
  mkdir -p /etc/caddy /var/lib/caddy
  chown -R caddy:caddy /var/lib/caddy 2>/dev/null || true

  cat > /etc/systemd/system/caddy.service <<'EOF'
[Unit]
Description=Caddy
Documentation=https://caddyserver.com/docs/
After=network.target network-online.target
Requires=network-online.target

[Service]
Type=notify
User=caddy
Group=caddy
ExecStart=/usr/local/bin/caddy run --environ --config /etc/caddy/Caddyfile
ExecReload=/usr/local/bin/caddy reload --config /etc/caddy/Caddyfile --force
TimeoutStopSec=5s
LimitNOFILE=1048576
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
}

if ! command -v caddy >/dev/null 2>&1; then
  install_caddy_binary
fi

mkdir -p /etc/caddy
if [ -f "$CADDYFILE" ] && ! grep -q "sb-tunnel-gui managed" "$CADDYFILE" 2>/dev/null; then
  cp "$CADDYFILE" "${CADDYFILE}.bak.$(date +%Y%m%d%H%M%S)"
  warn "检测到原有 ${CADDYFILE}，已自动备份"
fi

EMAIL_LINE=""
if [ -n "$ACME_EMAIL" ]; then
  EMAIL_LINE="    email ${ACME_EMAIL}"
fi

cat > "$CADDYFILE" <<EOF
# sb-tunnel-gui managed Caddyfile
{
${EMAIL_LINE}
    on_demand_tls {
        ask http://127.0.0.1:${ASK_PORT}/ask
    }
}

https://${BASE_DOMAIN} {
    handle /~!frp {
        reverse_proxy 127.0.0.1:${FRP_PORT} {
            transport http {
                versions 1.1
            }
        }
    }
    handle {
        respond "sb-tunnel relay active" 200
    }
}

https://*.${BASE_DOMAIN} {
    tls {
        on_demand
    }
    reverse_proxy 127.0.0.1:${VHOST_PORT} {
        header_up Host {host}
        header_up X-Forwarded-Host {host}
        header_up X-Forwarded-Proto {scheme}
        flush_interval -1
    }
}
EOF

CADDY_BIN="$(command -v caddy)"
"$CADDY_BIN" validate --config "$CADDYFILE" >/dev/null \
  || die "Caddyfile 校验失败，请检查 ${CADDYFILE}"

systemctl enable --now caddy >/dev/null 2>&1
systemctl restart caddy
say "Caddy 已配置并启动"

# ── 5. 防火墙放行 ─────────────────────────────────────────────────
step "5/6 配置系统防火墙放行 (80/tcp, 443/tcp, ${FRP_PORT}/tcp+udp)"
if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
  ufw allow 80/tcp >/dev/null 2>&1 || true
  ufw allow 443/tcp >/dev/null 2>&1 || true
  ufw allow "${FRP_PORT}/tcp" >/dev/null 2>&1 || true
  ufw allow "${FRP_PORT}/udp" >/dev/null 2>&1 || true
  say "ufw 防火墙规则已更新"
elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
  firewall-cmd --permanent --add-port=80/tcp >/dev/null 2>&1 || true
  firewall-cmd --permanent --add-port=443/tcp >/dev/null 2>&1 || true
  firewall-cmd --permanent --add-port="${FRP_PORT}/tcp" >/dev/null 2>&1 || true
  firewall-cmd --permanent --add-port="${FRP_PORT}/udp" >/dev/null 2>&1 || true
  firewall-cmd --reload >/dev/null 2>&1 || true
  say "firewalld 防火墙规则已更新"
else
  echo "  未检测到活动中的 ufw/firewalld，跳过本机防火墙配置"
fi

# ── 6. 验证与输出连接串 ──────────────────────────────────────────
emit_marker "verify_vps"
step "6/6 验证服务运行状态"
sleep 1
systemctl is-active --quiet sb-frps || die "sb-frps 未运行，请检查: journalctl -u sb-frps -n 30"
systemctl is-active --quiet sb-ask  || die "sb-ask 未运行，请检查: journalctl -u sb-ask -n 30"
systemctl is-active --quiet caddy   || die "caddy 未运行，请检查: journalctl -u caddy -n 30"

ASK_CODE="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:${ASK_PORT}/ask?domain=${BASE_DOMAIN}" || true)"
[ "$ASK_CODE" = "200" ] || warn "sb-ask 自检返回 HTTP ${ASK_CODE}（正常应为 200），请检查 journalctl -u sb-ask"

PORT_PART=""
if [ "$FRP_PORT" != "7000" ]; then
  PORT_PART=":${FRP_PORT}"
fi
QUERY_PART=""
if [ "$SERVER_HOST" != "$BASE_DOMAIN" ]; then
  QUERY_PART="?domain=${BASE_DOMAIN}"
fi
CONN_URI="sb-tunnel://${FRP_TOKEN}@${SERVER_HOST}${PORT_PART}${QUERY_PART}"
FIXED_EXAMPLE_URI="sb-tunnel://${FRP_TOKEN}@${SERVER_HOST}${PORT_PART}?domain=${BASE_DOMAIN}&sub=mcp"

cat <<EOF

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
  sb-tunnel VPS 部署完成！(frps + Caddy 自动泛域名 HTTPS)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
  基础域名     : ${BASE_DOMAIN}
  VPS 控制端   : ${SERVER_HOST}:${FRP_PORT}
  认证 Token   : ${FRP_TOKEN}

  一键导入连接串（直接复制粘贴到 sb-tunnel-gui）：
  ${CONN_URI}

  固定子域名示例（如 mcp.${BASE_DOMAIN}）：
  ${FIXED_EXAMPLE_URI}

  重要前置条件（若尚未设置，请务必在域名/云控制台完成）：
  1. DNS 解析添加 A 记录：*.${BASE_DOMAIN}  ->  <VPS 公网 IP>
     （建议同时添加 ${BASE_DOMAIN} -> <VPS 公网 IP>，勿开启 CDN 代理）
  2. 云控制台【安全组】放行端口：
     TCP 80、TCP 443、TCP ${FRP_PORT}（若使用 QUIC 协议再放行 UDP ${FRP_PORT}）
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
EOF
