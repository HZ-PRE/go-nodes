package utils

const GostTpl = `
{{- range . }}
[program:{{ .Name }}]
command=/gost/gost -L=tcp://:{{ .LocalPort }}/{{ .RemoteHost }}:{{ .RemotePort }} -L=udp://:{{ .LocalPort }}/{{ .RemoteHost }}:{{ .RemotePort }}
autorestart=true
directory=/gost/
stderr_logfile=/dev/null
stdout_logfile=/dev/null

{{ end }}
`
const WgetCmd = `
# 判断 wget 是否存在
if command -v wget >/dev/null 2>&1; then
    echo "wget 已安装: $(command -v wget)"
else
    echo "wget 未安装，开始安装..."

    # Debian / Ubuntu
    if command -v apt-get >/dev/null 2>&1; then
        sudo apt-get update
        sudo apt-get install -y wget

    # CentOS / RHEL 7
    elif command -v yum >/dev/null 2>&1; then
        sudo yum install -y wget

    # RHEL / CentOS / Fedora 新版
    elif command -v dnf >/dev/null 2>&1; then
        sudo dnf install -y wget

    # Alpine
    elif command -v apk >/dev/null 2>&1; then
        sudo apk add wget

    # Arch Linux
    elif command -v pacman >/dev/null 2>&1; then
        sudo pacman -Sy --noconfirm wget

    else
        echo "未识别的包管理器，请手动安装 wget"
        exit 1
    fi

    # 再次检查
    if command -v wget >/dev/null 2>&1; then
        echo "wget 安装成功"
    else
        echo "wget 安装失败"
        exit 1
    fi
fi
`
const SupervisorCmd = `
# 判断 supervisorctl 是否存在
if command -v supervisorctl >/dev/null 2>&1; then
    echo "supervisor 已安装"
else
    echo "supervisor 未安装，开始安装..."

    # Debian / Ubuntu
    if command -v apt-get >/dev/null 2>&1; then
        apt-get update -y
        apt-get install -y supervisor

        systemctl enable supervisor 2>/dev/null || true
        systemctl restart supervisor 2>/dev/null || true

    # CentOS / RHEL 7
    elif command -v yum >/dev/null 2>&1; then
        yum install -y epel-release
        yum install -y supervisor

        systemctl enable supervisord 2>/dev/null || true
        systemctl restart supervisord 2>/dev/null || true

    # RHEL / Rocky / AlmaLinux / Fedora
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y supervisor

        systemctl enable supervisord 2>/dev/null || true
        systemctl restart supervisord 2>/dev/null || true

    # Alpine
    elif command -v apk >/dev/null 2>&1; then
        apk add supervisor

        rc-update add supervisord default 2>/dev/null || true
        service supervisord restart 2>/dev/null || true

    # Arch Linux
    elif command -v pacman >/dev/null 2>&1; then
        pacman -Sy --noconfirm supervisor

        systemctl enable supervisord 2>/dev/null || true
        systemctl restart supervisord 2>/dev/null || true

    else
        echo "未识别的包管理器，请手动安装 supervisor"
        exit 1
    fi

    # 再次检查
    if command -v supervisorctl >/dev/null 2>&1; then
        echo "supervisor 安装成功"
    else
        echo "supervisor 安装失败"
        exit 1
    fi
fi
`
const NodeUpCmd = `cat > /opt/node_up.sh <<'EOF'
#!/usr/bin/env bash
# node_up.sh — 检测本机公网 IPv4 变化并上报远程
# 用法: ./node_up.sh
# 可配环境变量: IP_FILE / UPDATE_URL / CURL_TIMEOUT

set -euo pipefail

# cron 环境 PATH 兜底
export PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:${PATH:-}"

IP_FILE="${IP_FILE:-/opt/current_ip.txt}"
UPDATE_URL="${UPDATE_URL:-https://log-files.markoctopus.cc/api/openv1/updateNodeUp}"
CURL_TIMEOUT="${CURL_TIMEOUT:-5}"

log() { echo "[$(date '+%Y-%m-%d %H:%M:%S')] $*"; }

# 1. 读取本地保存的旧 IP
old_ip=""
if [[ -f "$IP_FILE" ]]; then
    old_ip=$(tr -d '[:space:]' < "$IP_FILE" || true)
fi
log "旧IP: ${old_ip:-<空>}"

# 2. 获取新 IP（强制 IPv4）
new_ip=$(curl -4 -s --max-time "$CURL_TIMEOUT" ifconfig.me 2>/dev/null | tr -d '[:space:]' || true)
if [[ -z "$new_ip" ]]; then
    log "获取新IP失败"
    exit 1
fi

# 简单校验：必须是 IPv4
if ! [[ "$new_ip" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; then
    log "新IP格式异常: $new_ip"
    exit 1
fi
log "新IP: $new_ip"

# 3. IP 没变，直接退出
if [[ "$old_ip" == "$new_ip" ]]; then
    log "IP未变化，跳过上报"
    exit 0
fi

# 4. 首次运行（无旧IP）：只保存，不上报
if [[ -z "$old_ip" ]]; then
    mkdir -p "$(dirname "$IP_FILE")"
    tmp=$(mktemp)
    printf '%s\n' "$new_ip" > "$tmp"
    mv "$tmp" "$IP_FILE"
    log "首次运行，已保存新IP: $new_ip"
    exit 0
fi

# 5. 请求远程，成功才保存
log "上报: $old_ip -> $new_ip"
if curl -fsS --max-time 10 "${UPDATE_URL}/${old_ip}/${new_ip}" >/dev/null; then
    mkdir -p "$(dirname "$IP_FILE")"
    tmp=$(mktemp)
    printf '%s\n' "$new_ip" > "$tmp"
    mv "$tmp" "$IP_FILE"
    log "更新成功，已保存新IP"
else
    log "远程请求失败，保留旧IP，不保存"
    exit 1
fi
EOF
chmod 0755 /opt/node_up.sh
cat > /etc/systemd/system/node-up.service <<'EOF'
[Unit]
Description=Update node public IP

[Service]
Type=oneshot
ExecStart=/opt/node_up.sh
EOF

cat > /etc/systemd/system/node-up.timer <<'EOF'
[Unit]
Description=Run node-up every minute

[Timer]
Unit=node-up.service
OnCalendar=*-*-* *:*:00
Persistent=true

[Install]
WantedBy=timers.target
EOF

systemctl daemon-reload
systemctl enable --now node-up.timer
systemctl list-timers --all | grep node-up || true
echo "started"`
