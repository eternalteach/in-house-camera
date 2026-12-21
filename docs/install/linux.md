# 리눅스 서버 설치 안내 (초안)

> **초안입니다.** 아직 앱 코드가 없어서, 이미지 이름, 환경 변수 이름, 첫 실행 화면처럼 코드에 달린 부분은 바뀔 수 있습니다. 그런 부분은 **[초안]** 으로 표시했습니다.
>
> 시놀로지에서 Container Manager를 쓸 수 없거나, 미니 PC를 따로 두는 경우(설계 문서 10.2 B안)를 위한 안내입니다. 시놀로지에 바로 설치한다면 [시놀로지 설치 안내](synology.md)를 보세요. 설계 배경은 [설계 문서 10.5절](../design.md#105-컨테이너-구성과-마운트-경로)에 있습니다. 이 안내는 설계 문서 v0.9 기준입니다.

명령은 Ubuntu 24.04 / Debian 12 기준입니다. `$`로 시작하는 줄은 터미널에 입력하는 명령입니다(`$`는 빼고 입력).

---

## 0. 시작하기 전에

| 확인할 것 | 필요한 이유 |
|-----------|-------------|
| 64비트 리눅스 (x86_64 또는 ARM64) | 이미지가 두 종류만 제공될 예정 **[초안]** |
| 서버 내부 IP 고정 | 공유기의 "DHCP 고정 할당" 사용 |
| 랜 포트 2개 (권장) | 카메라 전용 망(구성 A) |
| 녹화를 NAS에 둘지, 서버 디스크에 둘지 | 4단계가 달라짐 |
| 시간 동기화 | `timedatectl`에서 "System clock synchronized: yes". 시간이 틀리면 2단계 인증(OTP), 인증서, 녹화 시각이 모두 틀어짐 |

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
$ sudo mkdir -p /srv/in-house-camera/data/{go2rtc,wireguard}
$ sudo chown -R camsvc:camsvc /srv/in-house-camera/data
$ sudo chmod 750 /srv/in-house-camera/data
$ sudo mkdir -p /srv/in-house-camera/compose          # compose 파일은 데이터 폴더 밖 (root 소유)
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

### 4-B. 시놀로지 NAS에 녹화 (SMB 3, 암호화)

녹화는 계정과 비밀번호로 접속하고 전송을 암호화하는 SMB 3로 NAS에 보냅니다(설계 문서 7.7 ⑥, 10.2). 같은 망에서 패킷을 잡아도 영상을 볼 수 없고, 서버 주소를 사칭해도 비밀번호 없이는 붙을 수 없습니다. NFS는 쓰지 않습니다.

**시놀로지 쪽:**

1. [시놀로지 안내 3-2](synology.md#3-2-camera-recordings-녹화)대로 `camera-recordings` 공유 폴더를 만듭니다(휴지통 끔, 스냅샷 제외). 단, 권한은 아래 2번의 `camrec` 계정에 줍니다.
2. **제어판 > 사용자 및 그룹 > 사용자 > 생성**으로 녹화 전용 계정 `camrec`을 만듭니다.
   - 비밀번호: 길고 무작위로 (서버의 자격 증명 파일에만 넣습니다)
   - `administrators` 그룹에 넣지 않음
   - 공유 폴더 권한: `camera-recordings`만 **읽기/쓰기**, 나머지는 접근 금지
   - 응용 프로그램 권한: **SMB만 허용**, 나머지(DSM, File Station 등)는 거부
3. **제어판 > 파일 서비스 > SMB: SMB 서비스 활성화**
4. 같은 화면 **고급 설정 [확인 필요: DSM 7.2 메뉴 이름]**
   - 최소 SMB 프로토콜: **SMB3**
   - 전송 암호화 모드: **강제** (지원하지 않는 기기는 접속할 수 없게)
5. DSM 방화벽([시놀로지 안내 10단계](synology.md#10-dsm-보안-설정-점검))에 규칙 추가: **445/TCP, 출발지 서버 `192.168.0.20`만 허용.**

**서버 쪽:**

```sh
$ sudo apt install -y cifs-utils
$ sudo mkdir -p /srv/in-house-camera/recordings
$ sudo install -m 600 /dev/null /root/.smb-camrec
$ sudo nano /root/.smb-camrec
```

`/root/.smb-camrec` 내용 (root만 읽을 수 있음):

```
username=camrec
password=시놀로지에서-만든-비밀번호
```

`/etc/fstab`에 한 줄 추가 (`uid=`, `gid=`는 2단계에서 확인한 `camsvc` 번호):

```
//192.168.0.10/camera-recordings  /srv/in-house-camera/recordings  cifs  credentials=/root/.smb-camrec,vers=3.1.1,seal,uid=998,gid=998,file_mode=0640,dir_mode=0750,hard,_netdev,nofail  0  0
```

- `seal`: 전송 암호화를 요구합니다. NAS가 암호화를 못 하면 붙지 않습니다.
- `uid=`, `gid=`: 서버에서는 모든 파일이 `camsvc` 소유로 보입니다. NFS와 달리 NAS와 서버의 사용자 번호를 맞출 필요가 없습니다.

```sh
$ sudo mount -a
$ mount | grep camera-recordings          # 옵션에 seal이 보여야 함
$ sudo -u camsvc touch /srv/in-house-camera/recordings/.write-test && echo OK
$ sudo rm /srv/in-house-camera/recordings/.write-test
```

`OK`가 나오면 됩니다.

**녹화 버퍼 (NAS에 녹화할 때 필수):** 녹화는 먼저 서버 디스크의 버퍼에 쓰고, 완성된 조각을 camserver가 NAS로 옮깁니다. NAS 연결이 끊겨도 녹화가 멈추지 않게 하기 위해서입니다(설계 문서 10.2). 버퍼는 반드시 서버 자체 디스크에 둡니다.

```sh
$ sudo mkdir -p /srv/in-house-camera/buffer
$ sudo chown camsvc:camsvc /srv/in-house-camera/buffer
$ sudo chmod 750 /srv/in-house-camera/buffer
```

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

   > Docker를 설치하면 이 값이 1로 바뀌는 것이 정상입니다. 그래서 6단계의 방화벽 규칙(`ufw route deny`)으로 두 망 사이 전달을 막습니다.

4. **카메라 망 시간 서버:** 카메라 망에는 인터넷이 없어 카메라 시계가 어긋납니다. 서버를 시간 서버로 씁니다(chrony 예시).

   ```sh
   $ sudo apt install -y chrony
   $ echo "allow 192.168.50.0/24" | sudo tee /etc/chrony/conf.d/camera-net.conf
   $ sudo systemctl restart chrony
   ```

   camserver는 카메라를 등록할 때 지원하는 카메라의 시간 서버를 `192.168.50.2`로 설정합니다 **[초안]**.

5. **(브라우저 카메라 페이지를 쓸 때만) 카메라 망의 DNS를 서버로 지정합니다.** 안드로이드 카메라 앱은 필요 없습니다. 카메라 망 공유기의 DHCP DNS 서버를 `192.168.50.2`로 바꾸거나, 휴대폰마다 Wi-Fi DNS를 직접 넣습니다. 방법은 [시놀로지 안내 5단계 9번](synology.md#5-카메라-전용-망-연결-구성-a-권장)과 같습니다. Ubuntu의 기본 DNS 캐시(systemd-resolved)는 `127.0.0.53`에서만 들으므로 camserver가 `192.168.50.2:53`을 여는 것과 겹치지 않습니다. dnsmasq 같은 다른 DNS 서버를 설치해 두었다면 겹칠 수 있습니다.

---

## 6. 방화벽 (ufw 예시) **[초안]**

```sh
$ sudo ufw default deny incoming
$ sudo ufw allow from 192.168.0.0/24 to any port 22 proto tcp          # SSH (관리 PC 대역)
$ sudo ufw allow from 192.168.0.0/24 to any port 8443 proto tcp        # 웹앱
$ sudo ufw allow from 192.168.0.0/24 to any port 8555                  # WebRTC (TCP·UDP)
$ sudo ufw allow from 192.168.50.0/24 to any port 8443 proto tcp       # 휴대폰 카메라 송출
$ sudo ufw allow from 192.168.50.0/24 to any port 8555
$ sudo ufw allow from 192.168.50.0/24 to any port 123 proto udp        # 카메라 망 시간 서버
$ sudo ufw allow from 192.168.50.0/24 to any port 53                   # 카메라 망 서버 이름 풀이 (브라우저 카메라 페이지를 쓸 때만)
$ sudo ufw allow from 192.168.50.0/24 to any port 37020 proto udp      # ONVIF 검색 응답 [초안: 실제 포트는 설정 화면에 표시]
$ sudo ufw route deny from 192.168.50.0/24 to 192.168.0.0/24          # 카메라 망 → 기존 망 전달 금지
$ sudo ufw route deny from 192.168.0.0/24 to 192.168.50.0/24          # 기존 망 → 카메라 망 전달 금지
$ sudo ufw enable
```

- 공유기 WireGuard 모드라면 WireGuard 대역(예: `10.6.0.0/24`)도 8443과 8555를 허용합니다. 공유기가 VPN 단말 주소를 공유기 주소로 바꿔 넘긴다면 이미 `192.168.0.0/24` 규칙에 들어갑니다.
- 앱 관리 WireGuard 모드라면 `sudo ufw allow 51820/udp`와, WireGuard 대역(앱이 정한 값)에서 8443·8555 허용을 추가합니다. 터널에서 다른 기기로의 전달은 WireGuard 컨테이너가 막습니다(설계 문서 7.2).

---

## 7. docker-compose.yml **[초안]**

`/srv/in-house-camera/compose/docker-compose.yml`:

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
      CAMSERVER_HTTPS_PORT: "8443"
      CAMSERVER_DATA_DIR: /data
      CAMSERVER_RECORDINGS_DIR: /recordings
      # CAMSERVER_BUFFER_DIR: /buffer     # 4-B(NAS에 녹화)일 때만 주석 해제
      CAMSERVER_ADMIN_LISTEN: "192.168.0.20"
      CAMSERVER_CAMERA_LISTEN: "192.168.50.2"
      CAMSERVER_GO2RTC_URL: http://127.0.0.1:1984
      CAMSERVER_LOG_LEVEL: info
    cap_drop: [ALL]                       # 리눅스 권한 모두 버림
    cap_add: [NET_BIND_SERVICE]           # 카메라 망 DNS(53)용. 브라우저 카메라 페이지를 쓰지 않으면 이 줄 삭제 [초안]
    security_opt: ["no-new-privileges:true"]
    volumes:
      - /srv/in-house-camera/data:/data
      - /srv/in-house-camera/recordings:/recordings
      # - /srv/in-house-camera/buffer:/buffer   # 4-B(NAS에 녹화)일 때만 주석 해제
    depends_on:
      - go2rtc

  go2rtc:
    image: alexxit/go2rtc:1.9.9            # [초안] PoC에서 확정한 버전으로 고정
    container_name: go2rtc
    restart: unless-stopped
    network_mode: host
    user: "998:998"
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    environment:
      TZ: Asia/Seoul
    # 두 번째 -config(한 줄 설정)가 설정 파일보다 우선합니다. 관리 API와 내부 RTSP를
    # 서버 안(127.0.0.1)에만 열고, 실행할 수 있는 프로그램을 ffmpeg로 제한합니다.
    # 이 줄은 지우거나 고치지 마세요. [초안] 허용 경로는 구현하면서 확정
    command:
      - go2rtc
      - -config
      - /config/go2rtc.yaml
      - -config
      - '{"api":{"listen":"127.0.0.1:1984","allow_paths":["/api","/api/streams","/api/webrtc","/api/ws","/api/frame.jpeg"]},"rtsp":{"listen":"127.0.0.1:8554"},"exec":{"allow_paths":["ffmpeg"]}}'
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

> **왜 443이 아니라 8443인가:** 컨테이너를 root가 아닌 사용자로 돌리면서 host 네트워크를 쓰면, `cap_add: NET_BIND_SERVICE`를 넣어도 1024 미만 포트(443)를 열 수 없습니다. 권한이 실행 파일에 따로 주어져야 하기 때문입니다. 그래서 시놀로지와 같은 8443을 씁니다. 주소는 `https://192.168.0.20:8443`입니다.

---

## 8. 시작과 첫 접속

```sh
$ cd /srv/in-house-camera/compose
$ sudo docker compose up -d
$ sudo docker compose ps
$ sudo docker compose logs camserver | grep -E "setup code|fingerprint"     # [초안] 첫 실행 코드와 임시 인증서 지문
```

브라우저에서 `https://192.168.0.20:8443`으로 접속해 설치 마법사를 진행합니다. 순서는 [시놀로지 안내 8단계](synology.md#8-첫-접속과-설치-마법사)와 같습니다.

---

## 9. 외부 접속 설정

[시놀로지 안내 9단계](synology.md#9-외부-접속-설정-둘-중-하나)와 같습니다. 차이점만 적습니다.

- **앱 관리 모드:** compose의 `wireguard` 주석을 풀고 `sudo docker compose up -d`. 공유기에서 UDP `51820` → `192.168.0.20`으로 포워딩. 일반 리눅스에는 보통 `/dev/net/tun`이 있어 시놀로지의 TUN 준비 단계는 필요 없습니다(`ls -l /dev/net/tun`으로 확인).
- **공유기 모드:** 단말 설정의 허용 주소를 `192.168.0.20/32` 하나로 두면 편하지만 보안 장치는 아닙니다(시놀로지 안내 9-A의 2번).

---

## 10. 업데이트 **[초안]**

```sh
$ cd /srv/in-house-camera/compose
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
0 4 * * * tar -C /srv/in-house-camera -czf - --exclude=data/logs --exclude=data/go2rtc data compose | gpg --batch --symmetric --passphrase-file /root/.camera-backup-pass -o /mnt/nas-backup/camera-data-$(date +\%F).tar.gz.gpg
```

- `/root/.camera-backup-pass`에 긴 암호를 넣고 `chmod 600`으로 둡니다. 이 암호는 서버 밖에도 안전하게 적어 둡니다.
- 실행 중인 DB를 그대로 복사하면 깨진 사본이 될 수 있습니다. 복원에 쓰는 것은 camserver가 매일 만드는 `data/backups/` 안의 파일(설치 마법사에서 정한 **백업 암호**로 암호화)이고, 위 명령은 그 파일을 서버 밖으로 옮기는 역할입니다. camserver 백업이 끝난 뒤에 돌도록 시각을 잡습니다 **[초안]**.

### 복원

```sh
$ cd /srv/in-house-camera/compose
$ sudo docker compose down
$ gpg --decrypt camera-data-2026-12-20.tar.gz.gpg | sudo tar -C /srv/in-house-camera -xzf -
$ sudo chown -R camsvc:camsvc /srv/in-house-camera/data
$ sudo docker compose up -d
```

- 새 서버라면 `camsvc`의 UID/GID를 확인하고 compose의 `user:` 값을 맞춥니다.
- camserver가 시작할 때 `data/backups/`의 가장 최근 파일로 복원할지 묻고 백업 암호를 받습니다 **[초안]**.
- 녹화 폴더 처리는 [시놀로지 안내 13단계](synology.md#13-복원)의 6번과 같습니다. 백업 뒤에 생긴 녹화는 지우지 않고 목록에 다시 넣습니다.

---

## 12. 문제 해결

| 증상 | 원인 | 해결 |
|------|------|------|
| `permission denied` (`/data` 또는 `/recordings`) | 폴더 소유자가 `camsvc`가 아님, `user:` 값이 다름 | `sudo chown -R camsvc:camsvc ...`, `id camsvc`로 번호 확인 |
| `go2rtc`·`wireguard` 폴더가 root 소유 | 없는 경로를 마운트해 Docker가 root로 만듦 | 3단계처럼 미리 만들고 `chown` |
| NAS 녹화 폴더가 붙지 않음 (`mount error(13)` 등) | `camrec` 비밀번호 틀림, SMB 응용 프로그램 권한 없음, DSM 방화벽 445 | 4-B 시놀로지 쪽 2·5번 확인 |
| NAS 녹화 폴더가 붙지 않음 (`mount error(95)` 등) | NAS가 SMB3나 암호화를 허용하지 않음 | 4-B 시놀로지 쪽 4번 확인 |
| NAS 녹화 폴더에 쓰기 실패 | fstab의 `uid=`, `gid=`가 `camsvc`와 다름 | `id camsvc`로 번호 확인 후 고치고 다시 붙이기 |
| `bind: address already in use` (53) | 서버의 다른 DNS 프로그램(dnsmasq 등)이 53을 모든 주소에서 씀 | `sudo ss -tulnp \| grep ':53 '`로 확인, 그 프로그램이 카메라 망 주소를 쓰지 않게 설정 |
| `database is locked` / DB 손상 | 데이터 폴더를 NFS·SMB에 둠 | 데이터 폴더를 서버 로컬 디스크로 옮김 |
| `bind: permission denied` (443 등 1024 미만 포트) | root가 아닌 사용자가 host 네트워크에서 1024 미만 포트 사용 | `CAMSERVER_HTTPS_PORT`를 8443으로 |
| `address already in use` | 다른 프로그램이 같은 포트 사용 | `sudo ss -tlnup \| grep -E '8443\|8555'`로 확인 후 포트 변경 |
| 영상이 검정 화면 | 8555 막힘, `CAMSERVER_ADMIN_LISTEN` 주소 틀림 | 6단계 방화벽, 실제 서버 주소 확인 |
| 서버 재부팅 후 녹화 폴더가 비어 보이고 "녹화 폴더 확인" 알림 | NAS 폴더가 컨테이너보다 늦게 붙음 | fstab의 `_netdev` 확인. camserver는 녹화 폴더의 표시 파일(`.in-house-camera-id`)이 없으면 NAS로 옮기기를 멈추고 버퍼에만 녹화하며 경고합니다. NAS 폴더가 붙으면 자동으로 이어 갑니다 **[초안]** |
| ONVIF 검색에 카메라가 안 보임 | 방화벽이 검색 응답을 막음, 카메라 망 연결 안 됨 | 6단계의 ONVIF 검색 응답 포트 규칙 확인, 안 되면 RTSP 주소 직접 입력 |
| 시간이 9시간 어긋남 | 시간대 미설정 | 두 컨테이너에 `TZ: Asia/Seoul` |
