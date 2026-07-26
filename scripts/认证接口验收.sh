#!/usr/bin/env bash
set -euo pipefail

command -v curl >/dev/null || {
  echo "缺少 curl，无法执行认证接口验收。" >&2
  exit 1
}
command -v jq >/dev/null || {
  echo "缺少 jq，无法执行认证接口验收。" >&2
  exit 1
}

base_url="${TIGERCLUB_GATEWAY_URL:-http://localhost:8080}"
account="auth-e2e-$(date +%s)-$$@example.com"
password="TigerClub验收口令-$(date +%s)"
nickname="认证验收用户"
work_dir="$(mktemp -d)"
user_id=""

cleanup() {
  if [[ -n "${user_id}" ]] && docker inspect tigerclub-mysql >/dev/null 2>&1; then
    docker exec tigerclub-mysql mysql -utiger -ptiger tigerclub \
      -e "DELETE FROM user_token WHERE user_id=${user_id};
          DELETE FROM user_registration WHERE user_id=${user_id};
          DELETE FROM user_profile WHERE id=${user_id};
          DELETE FROM user_auth WHERE user_id=${user_id};" >/dev/null 2>&1 || true
  fi
  rm -rf "${work_dir}"
}
trap cleanup EXIT

request() {
  local name="$1"
  local method="$2"
  local path="$3"
  local body="${4:-}"
  local token="${5:-}"
  local args=(
    --silent
    --show-error
    --output "${work_dir}/${name}.json"
    --write-out "%{http_code} %{time_total}"
    --request "${method}"
    "${base_url}${path}"
  )
  if [[ -n "${body}" ]]; then
    args+=(--header "Content-Type: application/json" --data "${body}")
  fi
  if [[ -n "${token}" ]]; then
    args+=(--header "Authorization: Bearer ${token}")
  fi
  curl "${args[@]}"
}

assert_status() {
  local actual="$1"
  local expected="$2"
  local name="$3"
  local status="${actual%% *}"
  if [[ "${status}" != "${expected}" ]]; then
    echo "${name} 状态错误：期望 ${expected}，实际 ${status}" >&2
    jq . "${work_dir}/${name}.json" >&2 || true
    exit 1
  fi
}

register_result="$(request register POST /api/auth/register "{
  \"account_type\":\"email\",
  \"account\":\"${account}\",
  \"password\":\"${password}\",
  \"nickname\":\"${nickname}\",
  \"device_id\":\"auth-e2e\",
  \"device_name\":\"认证验收设备\"
}")"
assert_status "${register_result}" 200 register
jq -e '.code == "0" and .data.user.nickname == "认证验收用户"' \
  "${work_dir}/register.json" >/dev/null

user_id="$(jq -r '.data.user_id' "${work_dir}/register.json")"
access_token="$(jq -r '.data.access_token' "${work_dir}/register.json")"
refresh_token="$(jq -r '.data.refresh_token' "${work_dir}/register.json")"

session_result="$(request session GET /api/auth/session "" "${access_token}")"
assert_status "${session_result}" 200 session

refresh_result="$(request refresh POST /api/auth/refresh \
  "{\"refresh_token\":\"${refresh_token}\"}")"
assert_status "${refresh_result}" 200 refresh
new_access_token="$(jq -r '.data.access_token' "${work_dir}/refresh.json")"
new_refresh_token="$(jq -r '.data.refresh_token' "${work_dir}/refresh.json")"
[[ "${new_access_token}" != "${access_token}" ]]
[[ "${new_refresh_token}" == "${refresh_token}" ]]

old_session_result="$(request old-session GET /api/auth/session "" "${access_token}")"
assert_status "${old_session_result}" 401 old-session

logout_result="$(request logout POST /api/auth/logout "" "${new_access_token}")"
assert_status "${logout_result}" 200 logout

revoked_session_result="$(request revoked-session GET /api/auth/session "" "${new_access_token}")"
assert_status "${revoked_session_result}" 401 revoked-session
revoked_refresh_result="$(request revoked-refresh POST /api/auth/refresh \
  "{\"refresh_token\":\"${refresh_token}\"}")"
assert_status "${revoked_refresh_result}" 401 revoked-refresh

wrong_login_result="$(request wrong-login POST /api/auth/login "{
  \"account_type\":\"email\",
  \"account\":\"${account}\",
  \"password\":\"错误但长度足够且不能通过认证的验收口令\"
}")"
assert_status "${wrong_login_result}" 401 wrong-login

login_times="${work_dir}/login-times.txt"
for index in $(seq 1 10); do
  result="$(request "login-${index}" POST /api/auth/login "{
    \"account_type\":\"email\",
    \"account\":\"${account}\",
    \"password\":\"${password}\",
    \"device_id\":\"auth-e2e-${index}\",
    \"device_name\":\"认证性能验收设备\"
  }")"
  assert_status "${result}" 200 "login-${index}"
  echo "${result#* }" >>"${login_times}"
done
performance_access_token="$(jq -r '.data.access_token' "${work_dir}/login-10.json")"

session_times="${work_dir}/session-times.txt"
for index in $(seq 1 30); do
  result="$(request "session-${index}" GET /api/auth/session "" "${performance_access_token}")"
  assert_status "${result}" 200 "session-${index}"
  echo "${result#* }" >>"${session_times}"
done

login_p95_seconds="$(
  sort -n "${login_times}" |
    awk 'NR == 10 { values[NR] = $1 } { values[NR] = $1 } END { print values[10] }'
)"
session_p95_seconds="$(
  sort -n "${session_times}" |
    awk 'NR == 29 { value = $1 } END { print value }'
)"
login_p95_ms="$(awk -v value="${login_p95_seconds}" 'BEGIN { printf "%.2f", value * 1000 }')"
session_p95_ms="$(awk -v value="${session_p95_seconds}" 'BEGIN { printf "%.2f", value * 1000 }')"

storage_result="$(
  docker exec tigerclub-mysql mysql -N -utiger -ptiger tigerclub \
    -e "SELECT
          password_hash LIKE '\$argon2id\$%',
          LENGTH(password_hash) > 40,
          (SELECT COUNT(*) FROM user_token
            WHERE user_id=${user_id}
              AND access_token_hash REGEXP '^[0-9a-f]{64}$'
              AND refresh_token_hash REGEXP '^[0-9a-f]{64}$')
        FROM user_auth
        WHERE user_id=${user_id};" 2>/dev/null
)"
read -r argon_hash long_hash hashed_session_count <<<"${storage_result}"
if [[ "${argon_hash}" != "1" || "${long_hash}" != "1" || "${hashed_session_count}" -lt 1 ]]; then
  echo "数据库密码或令牌摘要存储检查失败：${storage_result}" >&2
  exit 1
fi

echo "认证接口验收通过。"
echo "- 注册、登录、刷新、旧 access 失效、退出、撤销后拒绝：通过"
echo "- Argon2id 密码和 SHA-256 令牌摘要存储：通过"
echo "- 登录 P95（10 次顺序请求，本机 Docker）：${login_p95_ms} ms"
echo "- Token 校验 P95（30 次顺序请求，本机 Docker）：${session_p95_ms} ms"
