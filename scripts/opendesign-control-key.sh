#!/usr/bin/env bash
# 通过 OpenDesign 的设备授权流程（和 `vela login` / magpie 插件登录相同）
# 获取账号的 control key（vela_ctrl_...）。只打印 controlKey 和可选的
# workspaceId，不打印 runtime key 或 device secret。
set -euo pipefail

API="https://amr-api.open-design.ai"
HOST="$(hostname)"

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "缺少命令: $1" >&2; exit 1; }
}
need curl
need jq

start=$(curl -sS -X POST "$API/api/v1/cli/device-authorizations" \
  -H 'content-type: application/json' \
  -H 'accept: application/json' \
  -d "$(jq -nc --arg host "$HOST" '{cliVersion: "1.0.0", host: $host, profile: "prod"}')")

device_id=$(jq -r '.deviceId // empty' <<<"$start")
device_secret=$(jq -r '.deviceSecret // empty' <<<"$start")
activation_url=$(jq -r '.activationUrl // empty' <<<"$start")
user_code=$(jq -r '.userCode // empty' <<<"$start")
poll_interval=$(jq -r '.pollIntervalSeconds // 2' <<<"$start")
expires_at=$(jq -r '.expiresAt // empty' <<<"$start")

if [ -z "$device_id" ] || [ -z "$device_secret" ]; then
  echo "创建设备授权失败: $start" >&2
  exit 1
fi

echo "在浏览器打开并批准下面的页面（几分钟内有效）："
echo "  $activation_url"
if [ -n "$user_code" ]; then
  echo "  确认码: $user_code"
fi
if [ -n "$expires_at" ]; then
  echo "  过期时间: $expires_at"
fi
echo

while :; do
  sleep "$poll_interval"
  token=$(curl -sS -X POST "$API/api/v1/cli/device-authorizations/$device_id/token" \
    -H 'content-type: application/json' \
    -H 'accept: application/json' \
    -d "$(jq -nc --arg s "$device_secret" '{deviceSecret: $s}')" || true)

  control_key=$(jq -r '.controlKey // empty' <<<"$token" 2>/dev/null || true)
  if [ -n "$control_key" ]; then
    echo "登录成功。"
    echo "controlKey=$control_key"
    # 顺手取一下当前活跃工作区；失败不影响 controlKey 的输出。
    ws=$(curl -sS "$API/api/v1/workspaces/current" \
      -H "Authorization: Bearer $control_key" \
      -H 'accept: application/json' 2>/dev/null | jq -r '.activeWorkspaceId // .workspaceId // empty' 2>/dev/null || true)
    if [ -n "$ws" ]; then
      echo "workspaceId=$ws"
    fi
    break
  fi

  status=$(jq -r '.status // .error // empty' <<<"$token" 2>/dev/null || true)
  case "$status" in
    expired|canceled|cancelled|denied|rejected|invalid_device_secret)
      echo "授权失败或已过期: $status" >&2
      exit 1
      ;;
  esac
  # 其余情况是还在等待批准，继续轮询。
done
