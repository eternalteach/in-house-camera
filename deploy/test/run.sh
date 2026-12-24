#!/bin/bash
# Installs the containers on this computer in a small test network, checks how
# they are locked down, and runs server/e2e. Needs root, Docker, Go, ffprobe,
# iproute2 and an image called in-house-camera:prototype.
#   KEEP=1 leaves everything running.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
project=ihc-test
server=192.168.77.1 camera=192.168.77.31
compose="docker compose -p $project -f $PWD/compose.yaml --env-file $work/env"

cleanup() {
  [ -n "${KEEP:-}" ] && { echo "left running: $compose, data in $work"; return; }
  $compose down -v >/dev/null 2>&1 || true
  [ -n "${campid:-}" ] && kill "$campid" 2>/dev/null || true
  ip link del ihc-lan 2>/dev/null || true
  ip netns del ihc-cam 2>/dev/null || true
  rm -r "$work"
}
trap cleanup EXIT

# A pretend home network: this server and one camera on it.
ip netns add ihc-cam
ip link add ihc-lan type veth peer name cam0 netns ihc-cam
ip addr add $server/24 dev ihc-lan
ip link set ihc-lan up
ip -n ihc-cam addr add $camera/24 dev cam0
ip -n ihc-cam link set cam0 up
ip -n ihc-cam link set lo up
ip -n ihc-cam route add default via $server
(cd ../server && CGO_ENABLED=0 go build -o "$work/fakecam" ./cmd/fakecam)
ip netns exec ihc-cam "$work/fakecam" 0.0.0.0:554 >/dev/null 2>&1 &
campid=$!

mkdir "$work/data"
chown 1234:1234 "$work/data"
chmod 711 "$work"
cat > "$work/env" <<EOF
PUID=1234
PGID=1234
DATA_DIR=$work/data
ADMIN_LISTEN=$server
CAMERA_SUBNETS=192.168.77.0/24
HTTPS_PORT=18443
MEDIA_PORT=18555
GO2RTC_API_PORT=11984
GO2RTC_RTSP_PORT=18554
EOF
$compose up -d --quiet-pull --wait

fail() { echo "FAIL: $*"; exit 1; }
for c in camserver go2rtc; do
  id=$($compose ps -q $c)
  got=$(docker inspect -f '{{.Config.User}} {{.HostConfig.ReadonlyRootfs}} {{.HostConfig.CapDrop}} {{.HostConfig.SecurityOpt}} {{.HostConfig.Privileged}}' "$id")
  [ "$got" = "1234:1234 true [ALL] [no-new-privileges:true] false" ] || fail "$c runs with: $got"
done
docker inspect -f '{{range .Mounts}}{{.Destination}} {{end}}' "$($compose ps -q go2rtc)" | grep -q /data && fail "go2rtc sees the data folder"
[ "$(stat -c %a "$work/data/secrets")" = 700 ] || fail "secrets folder is open to others"

for port in 11984 18554; do
  ss -Hltn "sport = :$port" | awk '{print $4}' | grep -v '^127\.0\.0\.1:' && fail "port $port is open to the network"
done
ip netns exec ihc-cam bash -c "timeout 2 bash -c '</dev/tcp/$server/11984'" 2>/dev/null && fail "the camera reaches the go2rtc API"
[ "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:11984/api/streams)" = 401 ] || fail "go2rtc API without a password"

answer=$(printf 'DESCRIBE rtsp://127.0.0.1:18554/x RTSP/1.0\r\nCSeq: 1\r\n\r\n' | timeout 3 nc 127.0.0.1 18554 | head -1 || true)
[[ $answer == *401* ]] || fail "go2rtc RTSP without a password: $answer"
echo "containers are locked down"

E2E_URL=https://$server:18443 E2E_DATA=$work/data E2E_CAMERA=$camera:554 E2E_COMPOSE="$compose" \
  bash -c 'cd ../server && go test -tags e2e -count=1 -v ./e2e' | grep -vE '^=== '
exit "${PIPESTATUS[0]}"
