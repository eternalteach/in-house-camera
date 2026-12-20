# 리눅스 서버 설치 안내 (초안)

> **초안입니다.** 아직 앱 코드가 없어서, 이미지 이름, 환경 변수 이름, 첫 실행 화면처럼 코드에 달린 부분은 바뀔 수 있습니다. 그런 부분은 **[초안]** 으로 표시했습니다.
>
> 시놀로지에서 Container Manager를 쓸 수 없거나, 미니 PC를 따로 두는 경우(설계 문서 10.2 B안)를 위한 안내입니다. 시놀로지에 바로 설치한다면 [시놀로지 설치 안내](synology.md)를 보세요. 설계 배경은 [설계 문서 10.5절](../design.md#105-컨테이너-구성과-마운트-경로)에 있습니다.

명령은 Ubuntu 24.04 / Debian 12 기준입니다. `$`로 시작하는 줄은 터미널에 입력하는 명령입니다(`$`는 빼고 입력).

---

## 0. 시작하기 전에

| 확인할 것 | 필요한 이유 |
|-----------|-------------|
| 64비트 리눅스 (x86_64 또는 ARM64) | 이미지가 두 종류만 제공될 예정 **[초안]** |
| 서버 내부 IP 고정 | 공유기의 "DHCP 고정 할당" 사용 |
| 랜 포트 2개 (권장) | 카메라 전용 망(구성 A) |
| 녹화를 NAS에 둘지, 서버 디스크에 둘지 | 4단계가 달라짐 |

예시 값입니다. 내 환경에 맞게 바꿔 읽으세요.

| 항목 | 예시 |
|------|------|
| 서버 기존 망 주소 | `192.168.0.20` |
| 서버 카메라 망 주소 | `192.168.50.2` |
| 시놀로지 NAS 주소 (녹화 저장, B안) | `192.168.0.10` |
| 설치 폴더 | `/srv/in-house-camera` |

---

## 1. Docker 설치

Docker 공식 문서의 "Install Docker Engine" 안내대로 Docker Engine과 Compose 플러그인을 설치합니다. 설치 후 확인:

```sh
$ docker --version
$ docker compose version
```

---

## 2. 전용 사용자 만들기

```sh
$ sudo useradd --system --no-create-home --shell /usr/sbin/nologin camsvc
$ id camsvc
uid=998(camsvc) gid=998(camsvc) groups=998(camsvc)
```

`uid=`와 `gid=` 뒤 숫자(예: `998`, `998`)를 적어 둡니다.

---

## 3. 데이터 폴더 만들기

**데이터 폴더는 반드시 서버 자체 디스크에 둡니다.** DB(SQLite)를 NFS나 SMB 같은 네트워크 폴더에 두면 잠금이 깨져 DB가 손상될 수 있습니다.

```sh
$ sudo mkdir -p /srv/in-house-camera/data/{go2rtc,wireguard,compose}
$ sudo chown -R camsvc:camsvc /srv/in-house-camera/data
$ sudo chmod 750 /srv/in-house-camera/data
```

`secrets/` 등 나머지 하위 폴더는 camserver가 첫 실행 때 알맞은 권한으로 만듭니다 **[초안]**.

---

## 4. 녹화 폴더 만들기 (둘 중 하나)

### 4-A. 서버 디스크에 녹화

```sh
$ sudo mkdir -p /srv/in-house-camera/recordings
$ sudo chown camsvc:camsvc /srv/in-house-camera/recordings
$ sudo chmod 750 /srv/in-house-camera/recordings
```

### 4-B. 시놀로지 NAS에 녹화 (NFS)

**시놀로지 쪽:**

1. [시놀로지 안내 3-2](synology.md#3-2-camera-recordings-녹화)대로 `camera-recordings` 공유 폴더를 만듭니다(휴지통 끔, 스냅샷 제외).
2. **제어판 > 파일 서비스 > NFS: 켬** (NFSv4.1 권장)
3. **공유 폴더 > camera-recordings > 편집 > NFS 권한 > 생성**
   - 호스트 이름 또는 IP: 서버 주소 **`192.168.0.20` 하나만**
   - 권한: 읽기/쓰기
   - Squash: **"모든 사용자를 admin에 매핑" 하지 않음.** "매핑 없음"으로 두고, 서버의 `camsvc` UID/GID가 시놀로지 쪽에서도 쓰기 가능하도록 아래 4번을 합니다.
   - 보안: `sys`
4. 시놀로지의 `camsvc` 사용자 UID와 서버의 `camsvc` UID가 다르면 쓰기 권한 문제가 납니다. 둘 중 쉬운 방법을 씁니다.
   - 서버에서 `camsvc`를 시놀로지 `camsvc`와 같은 UID로 다시 만들기 (`sudo useradd --system -u 1027 ...`)
   - 또는 Squash를 "모든 사용자를 guest로 매핑"이 아닌 특정 사용자로 매핑할 수 있는 DSM 버전이면 `camsvc`로 매핑 **[확인 필요]**

**서버 쪽:**

```sh
$ sudo apt install -y nfs-common
$ sudo mkdir -p /srv/in-house-camera/recordings
```

`/etc/fstab`에 한 줄 추가:

```
192.168.0.10:/volume1/camera-recordings  /srv/in-house-camera/recordings  nfs  vers=4.1,hard,_netdev,nofail  0  0
```

```sh
$ sudo mount -a
$ sudo -u camsvc touch /srv/in-house-camera/recordings/.write-test && echo OK
$ sudo rm /srv/in-house-camera/recordings/.write-test
```

`OK`가 나오면 됩니다. NFS가 끊겼을 때 녹화가 서버 디스크에 잠시 쌓이는 동작은 설계 문서 10.2를 참고하세요 **[초안]**.

---

## 5. 카메라 전용 망 (구성 A, 권장)

1. 두 번째 랜 포트에 카메라 전용 공유기(인터넷 선 연결 안 함)를 연결합니다.
2. 두 번째 랜 포트에 고정 주소를 주고 **게이트웨이는 비웁니다.** netplan 예시(`/etc/netplan/60-camera-net.yaml`, 인터페이스 이름은 `ip link`로 확인):

   ```yaml
   network:
     version: 2
     ethernets:
       enp2s0:
         addresses: [192.168.50.2/24]
         dhcp4: false
   ```

   ```sh
   $ sudo netplan apply
   ```

3. **두 망 사이 전달(라우팅)이 꺼져 있는지** 확인합니다. `0`이어야 합니다.

   ```sh
   $ sysctl net.ipv4.ip_forward
   ```

   > Docker가 이 값을 1로 바꿀 수 있습니다. 6단계의 방화벽 규칙으로 두 망 사이 전달을 막습니다.

---

## 6. 방화벽 (ufw 예시) **[초안]**

```sh
$ sudo ufw default deny incoming
$ sudo ufw allow from 192.168.0.0/24 to any port 22 proto tcp          # SSH (관리 PC 대역)
$ sudo ufw allow from 192.168.0.0/24 to any port 443 proto tcp         # 웹앱
$ sudo ufw allow from 192.168.0.0/24 to any port 8555                  # WebRTC (TCP·UDP)
$ sudo ufw allow from 192.168.50.0/24 to any port 443 proto tcp        # 휴대폰 카메라 송출
$ sudo ufw allow from 192.168.50.0/24 to any port 8555
$ sudo ufw route deny from 192.168.50.0/24 to 192.168.0.0/24          # 카메라 망 → 기존 망 전달 금지
$ sudo ufw route deny from 192.168.0.0/24 to 192.168.50.0/24          # 기존 망 → 카메라 망 전달 금지
$ sudo ufw enable
```

- 공유기 WireGuard 모드라면 WireGuard 대역(예: `10.6.0.0/24`)도 443과 8555를 허용합니다.
- 앱 관리 WireGuard 모드라면 `sudo ufw allow 51820/udp`와, WireGuard 대역(앱이 정한 값) 허용을 추가합니다.

---

## 7. docker-compose.yml **[초안]**

`/srv/in-house-camera/data/compose/docker-compose.yml`:

```yaml
name: in-house-camera

services:
  camserver:
    image: ghcr.io/eternalteach/in-house-camera:0.1.0   # [초안] 아직 배포되지 않은 이미지
    container_name: camserver
    restart: unless-stopped
    network_mode: host
    user: "998:998"                       # camsvc의 UID:GID
    environment:
      TZ: Asia/Seoul
      CAMSERVER_HTTPS_PORT: "443"
      CAMSERVER_DATA_DIR: /data
      CAMSERVER_RECORDINGS_DIR: /recordings
      CAMSERVER_ADMIN_LISTEN: "192.168.0.20"
      CAMSERVER_CAMERA_LISTEN: "192.168.50.2"
      CAMSERVER_GO2RTC_URL: http://127.0.0.1:1984
      CAMSERVER_LOG_LEVEL: info
    cap_add:
      - NET_BIND_SERVICE                  # root가 아닌 사용자로 443 사용
    volumes:
      - /srv/in-house-camera/data:/data
      - /srv/in-house-camera/recordings:/recordings
    depends_on:
      - go2rtc

  go2rtc:
    image: alexxit/go2rtc:1.9.9            # [초안] PoC에서 확정한 버전으로 고정
    container_name: go2rtc
    restart: unless-stopped
    network_mode: host
    user: "998:998"
    environment:
      TZ: Asia/Seoul
    volumes:
      - /srv/in-house-camera/data/go2rtc:/config

  # ── 앱 관리 WireGuard 모드를 쓸 때만 주석(#)을 풉니다 ──
  # wireguard:
  #   image: <PoC에서 결정>                 # [초안]
  #   container_name: wireguard
  #   restart: unless-stopped
  #   network_mode: host
  #   cap_add:
  #     - NET_ADMIN
  #   devices:
  #     - /dev/net/tun:/dev/net/tun
  #   volumes:
  #     - /srv/in-house-camera/data/wireguard:/config
```

> 443 대신 8443 같은 1024 이상 포트를 쓰면 `cap_add: NET_BIND_SERVICE` 줄은 필요 없습니다. 이 경우 6단계 방화벽의 443도 같은 포트로 바꿉니다.

---

## 8. 시작과 첫 접속

```sh
$ cd /srv/in-house-camera/data/compose
$ sudo docker compose up -d
$ sudo docker compose ps
$ sudo docker compose logs camserver | grep "setup code"     # [초안] 첫 실행 코드
```

브라우저에서 `https://192.168.0.20`으로 접속해 설치 마법사를 진행합니다. 순서는 [시놀로지 안내 8단계](synology.md#8-첫-접속과-설치-마법사)와 같습니다.

---

## 9. 외부 접속 설정

[시놀로지 안내 9단계](synology.md#9-외부-접속-설정-둘-중-하나)와 같습니다. 차이점만 적습니다.

- **앱 관리 모드:** compose의 `wireguard` 주석을 풀고 `sudo docker compose up -d`. 공유기에서 UDP `51820` → `192.168.0.20`으로 포워딩.
- **공유기 모드:** 공유기 연결별 허용 주소를 `192.168.0.20/32` 하나로.

---

## 10. 업데이트 **[초안]**

```sh
$ cd /srv/in-house-camera/data/compose
# docker-compose.yml에서 이미지 태그를 새 버전으로 수정한 뒤
$ sudo docker compose pull
$ sudo docker compose up -d
$ sudo docker image prune -f        # 쓰지 않는 옛 이미지 정리
```

camserver는 시작할 때 DB 구조를 자동으로 고치기 전에 `data/backups/`에 자동 백업을 만듭니다. 문제가 생기면 태그를 되돌리고 11단계 복원을 합니다.

---

## 11. 백업과 복원

### 백업

| 무엇 | 백업 |
|------|------|
| `data/` (단, `logs/`, `go2rtc/` 제외) | **필수, 암호화해서** |
| `recordings/` | 하지 않음 (설계 결정) |

예시: 매일 새벽 3시에 암호화된 압축 파일을 NAS의 다른 공유 폴더로 복사.

```sh
$ sudo crontab -e
```

```
0 3 * * * tar -C /srv/in-house-camera -czf - --exclude=data/logs --exclude=data/go2rtc data | gpg --batch --symmetric --passphrase-file /root/.camera-backup-pass -o /mnt/nas-backup/camera-data-$(date +\%F).tar.gz.gpg
```

- `/root/.camera-backup-pass`에 긴 암호를 넣고 `chmod 600`으로 둡니다. 이 암호는 서버 밖에도 안전하게 적어 둡니다.
- 실행 중인 DB를 그대로 복사하면 드물게 깨진 사본이 될 수 있어서, camserver가 만든 `data/backups/` 안의 최신 DB 백업이 함께 들어가도록 했습니다 **[초안]**.

### 복원

```sh
$ sudo docker compose down
$ gpg --decrypt camera-data-2026-12-20.tar.gz.gpg | sudo tar -C /srv/in-house-camera -xzf -
$ sudo chown -R camsvc:camsvc /srv/in-house-camera/data
$ sudo docker compose up -d
```

새 서버라면 `camsvc`의 UID/GID를 확인하고 compose의 `user:` 값을 맞춥니다.

---

## 12. 문제 해결

| 증상 | 원인 | 해결 |
|------|------|------|
| `permission denied` (`/data` 또는 `/recordings`) | 폴더 소유자가 `camsvc`가 아님, `user:` 값이 다름 | `sudo chown -R camsvc:camsvc ...`, `id camsvc`로 번호 확인 |
| `go2rtc`·`wireguard` 폴더가 root 소유 | 없는 경로를 마운트해 Docker가 root로 만듦 | 3단계처럼 미리 만들고 `chown` |
| NFS 녹화 폴더에 쓰기 실패 | 서버와 시놀로지의 UID 불일치, NFS 권한에 서버 IP 누락 | 4-B의 3·4번 확인, `sudo -u camsvc touch`로 시험 |
| `database is locked` / DB 손상 | 데이터 폴더를 NFS·SMB에 둠 | 데이터 폴더를 서버 로컬 디스크로 옮김 |
| `bind: permission denied` (443) | root가 아닌 사용자가 1024 미만 포트 사용 | `cap_add: NET_BIND_SERVICE` 또는 8443 사용 |
| `address already in use` | 다른 웹 서버(nginx 등)가 같은 포트 사용 | `sudo ss -tlnp | grep 443`로 확인 후 포트 변경 |
| 영상이 검정 화면 | 8555 막힘, `CAMSERVER_ADMIN_LISTEN` 주소 틀림 | 6단계 방화벽, 실제 서버 주소 확인 |
| 서버 재부팅 후 녹화 폴더가 비어 보임 | NFS가 컨테이너보다 늦게 붙음 | fstab의 `_netdev` 확인, camserver는 녹화 폴더가 비어 있고 DB에 기록이 있으면 녹화를 멈추고 경고 **[초안]** |
| 시간이 9시간 어긋남 | 시간대 미설정 | 두 컨테이너에 `TZ: Asia/Seoul` |
