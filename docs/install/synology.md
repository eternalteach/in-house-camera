# 시놀로지 NAS 설치 안내 (초안)

> **초안입니다.** 아직 앱 코드가 없어서, 이미지 이름, 환경 변수 이름, 첫 실행 화면처럼 코드에 달린 부분은 바뀔 수 있습니다. 그런 부분은 **[초안]** 으로 표시했습니다. 시놀로지 DSM 메뉴 이름은 DSM 7.2 한국어 화면 기준이며, 버전에 따라 조금 다를 수 있습니다.
>
> 설계 배경은 [설계 문서 10.5절](../design.md#105-컨테이너-구성과-마운트-경로)을 참고하세요. 이 안내는 설계 문서 v0.12 기준입니다.

---

## 0. 시작하기 전에

| 확인할 것 | 어디서 | 필요한 이유 |
|-----------|--------|-------------|
| DSM 7.2 이상 | 제어판 > 정보 센터 | Container Manager가 필요 |
| 패키지 센터에 Container Manager가 있는지 | 패키지 센터에서 검색 | 없으면 이 NAS에는 설치할 수 없음 (리눅스 안내서의 별도 서버 방식 사용) |
| NAS 내부 IP 고정 | 공유기의 "DHCP 고정 할당" 또는 제어판 > 네트워크 | IP가 바뀌면 접속 주소와 설정이 깨짐 |
| 랜 포트 개수 | 제어판 > 네트워크 > 네트워크 인터페이스 | 2개면 카메라 전용 망(구성 A)을 만들 수 있음 |
| 녹화용 여유 공간 | 저장소 관리자 | 녹화 최대 용량을 정할 때 필요 |
| DuckDNS 이름과 토큰 | https://www.duckdns.org 에 로그인해 무료 이름(예: `myhome-cam`)을 하나 만들고 토큰을 적어 둠 | 가정용 기본 인증서 방식(설계 문서 7.4). 이름에 집 주소나 실명을 넣지 않음. 서버가 이 이름을 NAS 내부 주소로 맞추므로 IP는 비워 둬도 됨 **[초안]** |
| DuckDNS 로그인 계정의 2단계 인증 | DuckDNS 로그인에 쓰는 계정(Google, GitHub 등) | 이 계정이나 토큰을 빼앗기면 같은 이름의 정식 인증서로 가짜 서버를 만들 수 있음 |
| NAS 시간 동기화 | 제어판 > 지역 옵션 > 시간 | 시간이 틀리면 2단계 인증(OTP), 인증서, 녹화 시각이 모두 틀어짐. "NTP 서버와 동기화"가 켜져 있어야 함 |

이 안내에서 쓰는 예시 값입니다. 내 환경에 맞게 바꿔 읽으세요.

| 항목 | 예시 |
|------|------|
| NAS 기존 망 주소 (랜 포트 1) | `192.168.0.10` |
| NAS 카메라 망 주소 (랜 포트 2) | `192.168.50.2` |
| 볼륨 | `volume1` |
| 전용 사용자 | `camsvc` |

---

## 1. Container Manager 설치

1. **패키지 센터**를 엽니다.
2. `Container Manager`를 검색해 **설치**합니다.
3. 설치하면 `docker` 공유 폴더가 생깁니다(`/volume1/docker`). compose 파일은 여기에 둡니다(6단계).

---

## 2. 전용 사용자 만들기

컨테이너가 관리자 권한(root)으로 돌지 않도록 전용 사용자를 만듭니다.

1. **제어판 > 사용자 및 그룹 > 사용자 > 생성**
2. 이름: `camsvc`, 비밀번호: 길고 무작위로 (이 계정으로 로그인할 일은 없습니다)
3. 그룹: 기본 `users`만 두고 `administrators`에는 넣지 않습니다.
4. 공유 폴더 권한: 지금은 건너뜁니다(3단계에서 줍니다).
5. **응용 프로그램 권한: 모두 "거부"** 로 둡니다. (DSM, File Station, SMB 등)

---

## 3. 공유 폴더 2개 만들기

**제어판 > 공유 폴더 > 생성**으로 아래 두 폴더를 만듭니다.

### 3-1. `camera-data` (설정, DB, 키)

| 항목 | 값 |
|------|----|
| 이름 | `camera-data` |
| 위치 | `볼륨 1` |
| 내 네트워크 위치에서 이 공유 폴더 숨기기 | **켬** |
| 휴지통 사용 | 끔 |
| 암호화 | 끔 (Container Manager가 자동으로 열 수 없기 때문) |
| 권한 | `camsvc`: **읽기/쓰기**, 내 관리자 계정: **설치하는 동안만 읽기/쓰기** (10단계에서 거둠), 그 밖의 사용자와 그룹: **접근 금지** |

### 3-2. `camera-recordings` (녹화)

| 항목 | 값 |
|------|----|
| 이름 | `camera-recordings` |
| 위치 | `볼륨 1` (녹화 공간이 큰 볼륨) |
| 내 네트워크 위치에서 이 공유 폴더 숨기기 | **켬** |
| 휴지통 사용 | **끔** (켜면 지운 녹화가 공간을 비우지 않음) |
| 암호화 | 끔 (설계 결정) |
| 권한 | `camsvc`: **읽기/쓰기**, 그 밖의 사용자와 그룹: **접근 금지** |
| 공유 폴더 할당량 (선택) | 앱에서 정할 녹화 최대 용량보다 5% 정도 크게. 할당량을 쓰지 않아도 됩니다 |

- Snapshot Replication을 쓰고 있다면 `camera-recordings`는 스냅샷 대상에서 **빼세요.** 스냅샷이 지운 녹화를 붙잡아 공간이 줄지 않습니다.
- `camera-data`는 스냅샷 대상에 넣어도 됩니다.

### 3-3. 실제 경로 확인

**File Station**에서 각 공유 폴더를 오른쪽 클릭 > **속성**을 누르면 위치가 나옵니다. 예:

- `/volume1/camera-data`
- `/volume1/camera-recordings`

볼륨 번호가 다르면(예: `/volume2/...`) 아래 compose 파일의 경로를 그 값으로 바꿉니다.

- **볼륨 암호화를 쓸 생각이 있다면 지금 정하세요.** 녹화는 암호화하지 않는 것이 이 설계의 결정이라 켜지 않아도 됩니다. 다만 DSM 볼륨 암호화는 새로 만드는 볼륨에만 켤 수 있는 것으로 알려져 있어 **[시놀로지 공식 문서로 확인 필요]**, 나중에 바꾸려면 볼륨을 새로 만들고 자료를 옮겨야 합니다(설계 문서 7.7 ⑥).

### 3-4. 하위 폴더 2개 미리 만들기

File Station에서 `camera-data` 안에 아래 두 폴더를 만듭니다.

- `camera-data/setup` (3-5에서 인증서 정보를 넣는 곳)
- `camera-data/wireguard` (앱 관리 WireGuard 모드를 안 써도 만들어 둡니다. 없으면 Docker가 root 소유로 만들어 권한 오류가 납니다)

만든 뒤 각 폴더를 오른쪽 클릭 > **속성 > 권한**에서 `camsvc`가 읽기/쓰기로 상속되어 있는지 확인합니다. 그 밖의 하위 폴더(`db`, `secrets` 등)는 camserver가 첫 실행 때 만듭니다.

### 3-5. 인증서 정보 파일 만들기 **[초안]**

DuckDNS 토큰은 브라우저 화면이 아니라 파일로 넣습니다. 첫 화면은 아직 인증서가 없어, 거기에 토큰이나 비밀번호를 넣으면 같은 망의 공격자가 가로챌 수 있기 때문입니다(설계 문서 7.3).

PC의 메모장으로 `tls.conf` 파일을 만들어 File Station으로 `camera-data/setup`에 올립니다.

```
mode=duckdns
name=myhome-cam.duckdns.org
token=DuckDNS에서-받은-토큰
```

- 회사 도메인이 있으면 `mode=domain`, 외부 서비스에 이름을 두기 싫으면 `mode=private_ca` 한 줄만 적습니다(휴대폰마다 CA 설치 필요, 패스키 사용 어려움).
- camserver가 처음 시작할 때 읽고 토큰을 암호화해 옮긴 뒤 이 파일을 지웁니다. **PC에 남은 파일도 지우세요.**

---

## 4. `camsvc`의 UID와 GID 확인

compose 파일에 `camsvc`의 사용자 번호(UID)와 그룹 번호(GID)를 넣어야 합니다. SSH를 쓰지 않는 방법입니다.

1. **제어판 > 작업 스케줄러 > 생성 > 예약된 작업 > 사용자 정의 스크립트**
2. 일반: 작업 이름 `camsvc-id`, 사용자 **root**, "활성화" 체크 해제
3. 작업 설정 > 사용자 정의 스크립트:

   ```sh
   id camsvc > /volume1/camera-data/camsvc-id.txt
   ```

4. 저장한 뒤 목록에서 작업을 선택하고 **실행**합니다.
5. File Station에서 `camera-data/camsvc-id.txt`를 엽니다. 이런 줄이 보입니다.

   ```
   uid=1027(camsvc) gid=100(users) groups=100(users)
   ```

   여기서 `uid=` 뒤 숫자(예: `1027`)와 `gid=` 뒤 숫자(예: `100`)를 적어 둡니다.
6. 작업 스케줄러에서 `camsvc-id` 작업과 `camsvc-id.txt` 파일을 **지웁니다.**

> SSH를 쓸 수 있다면 `ssh 관리자계정@192.168.0.10` 접속 후 `id camsvc`로도 확인할 수 있습니다.

---

## 5. 카메라 전용 망 연결 (구성 A, 권장)

랜 포트가 2개일 때만 해당합니다(10번 IPv6 끄기는 1개여도 합니다). 1개면 [설계 문서 7.1](../design.md#71-네트워크-분리-공유기만-있는-환경)의 구성 B나 C를 보세요.

1. 남는 저가 공유기(또는 AP)를 하나 준비합니다. **인터넷(WAN) 선은 꽂지 않습니다.**
2. 그 공유기의 내부 주소 대역을 기존 망과 다르게 설정합니다. 예: 공유기 `192.168.50.1`, DHCP `192.168.50.100~199`.
3. 카메라용 Wi-Fi 이름과 **기존 Wi-Fi와 다른 긴 비밀번호**를 설정합니다. 지원하면 **WPA3만** 켭니다.
4. NAS 랜 포트 2를 이 공유기의 LAN 포트에 연결합니다.
5. **제어판 > 네트워크 > 네트워크 인터페이스 > LAN 2 > 편집**
   - 수동 구성, IP `192.168.50.2`, 서브넷 `255.255.255.0`
   - **기본 게이트웨이는 비워 둡니다.** (채우면 NAS의 인터넷 경로가 꼬일 수 있습니다)
6. **제어판 > 네트워크 > 일반**에서 기본 게이트웨이가 랜 포트 1(기존 공유기)로 되어 있는지 확인합니다.
7. 카메라와 카메라용 휴대폰을 이 카메라 망에 연결합니다. (카메라 첫 설정에 인터넷이 필요하면 그때만 잠시 WAN을 꽂았다가 뺍니다)
8. **NAS를 카메라 망의 시간 서버로 켭니다.** 제어판 > 지역 옵션 > **NTP 서비스** > "NTP 서비스 활성화". 카메라 망에는 인터넷이 없어 카메라 시계가 어긋나고, 시계가 어긋나면 ONVIF 인증과 움직임 이벤트가 실패할 수 있습니다. camserver는 카메라를 등록할 때 지원하는 카메라의 시간 서버를 `192.168.50.2`로 설정합니다 **[초안]**. 지원하지 않는 카메라는 카메라 설정 화면에서 직접 넣습니다.
9. **두 망 사이 전달을 막습니다 [확인 필요: DSM에서 시험 전].** Docker가 NAS의 IP 전달 기능을 켜기 때문에, 막아 두지 않으면 해킹된 카메라가 NAS를 거쳐 기존 망으로 패킷을 보낼 수 있습니다. **제어판 > 작업 스케줄러**에서 사용자 **root**로 같은 스크립트를 두 번 등록합니다. 하나는 **트리거된 작업 > 부트업**, 하나는 **예약된 작업**(매일, 1시간마다 반복)입니다. 방화벽 설정을 바꾸면 규칙이 지워질 수 있어 반복해서 넣습니다.

   ```sh
   CAM_IP=192.168.50.2      # NAS의 카메라 망 주소
   IF=$(ip -o -4 addr show | awk -v a="$CAM_IP/" 'index($4,a)==1{print $2}')
   [ -n "$IF" ] || { echo "카메라 망 인터페이스를 찾지 못함"; exit 1; }
   iptables -C FORWARD -i "$IF" -j DROP 2>/dev/null || iptables -I FORWARD 1 -i "$IF" -j DROP
   iptables -C FORWARD -o "$IF" -j DROP 2>/dev/null || iptables -I FORWARD 1 -o "$IF" -j DROP
   iptables -S FORWARD | head -n 5
   ```

   한 번 **실행**한 뒤 작업 결과에 `-i`와 `-o` 두 줄의 `DROP`이 보이면 됩니다. 이 규칙은 두 망 사이를 지나가는 패킷만 막고, NAS가 카메라에 직접 접속하는 것은 막지 않습니다.
10. **IPv6를 끕니다.** 제어판 > 네트워크 > 네트워크 인터페이스에서 LAN 1과 LAN 2를 각각 편집해 IPv6를 **끔**으로 둡니다. IPv6에서는 공유기의 NAT 보호가 없어 NAS가 인터넷에 바로 보일 수 있습니다(설계 문서 7.1). 랜 포트가 1개여도 LAN 1은 끕니다.
11. 카메라 망 공유기에 무선 기기끼리 통신을 막는 기능(AP 격리, 무선 격리)이 있으면 켭니다. NAS는 유선으로 연결하므로 카메라 영상을 받는 데 지장이 없는지 켠 뒤 확인합니다.
12. 카메라로 쓰는 안드로이드 폰은 카메라 앱이 페어링 QR로 서버 인증서를 확인하고 IP 주소로 바로 접속하므로, 카메라 망에 DNS를 따로 설정할 필요가 없습니다(설계 문서 7.4.1).

---

## 6. compose 파일 만들기

### 6-1. 프로젝트 폴더

File Station에서 `docker` 공유 폴더 안에 `in-house-camera` 폴더를 만듭니다. → `/volume1/docker/in-house-camera`

`camera-data`에 두지 않는 이유: `camera-data`는 설치가 끝나면 `camsvc`만 접근하게 잠그는데, compose 파일은 업데이트 때 관리자가 고쳐야 하기 때문입니다.

### 6-2. docker-compose.yml **[초안]**

아래에서 `1027:100`은 4단계에서 확인한 `UID:GID`로(`tmpfs`와 맨 아래 `volumes`의 `uid=`, `gid=`도 함께), 주소는 내 NAS 주소로 바꿉니다. **마운트 줄(`volumes:`)의 왼쪽은 NAS 경로, 오른쪽은 컨테이너 안 경로입니다. 오른쪽은 바꾸지 마세요.**

```yaml
name: in-house-camera

services:
  camserver:
    image: ghcr.io/eternalteach/in-house-camera:0.1.0   # [초안] 아직 배포되지 않은 이미지
    container_name: camserver
    restart: unless-stopped
    network_mode: host
    user: "1027:100"                      # camsvc의 UID:GID
    environment:
      TZ: Asia/Seoul
      CAMSERVER_HTTPS_PORT: "8443"        # DSM이 443을 쓰므로 8443
      CAMSERVER_DATA_DIR: /data
      CAMSERVER_RECORDINGS_DIR: /recordings
      CAMSERVER_ADMIN_LISTEN: "192.168.0.10"    # NAS 기존 망 주소
      CAMSERVER_CAMERA_LISTEN: "192.168.50.2"   # NAS 카메라 망 주소 (랜 포트 1개면 이 줄 삭제)
      CAMSERVER_CAMERA_SUBNETS: "192.168.50.0/24"   # 카메라가 있는 망(구성 C면 기존 망 대역). 이 밖의 카메라 주소는 거부
      CAMSERVER_GO2RTC_URL: http://127.0.0.1:1984
      CAMSERVER_LOG_LEVEL: info
    cap_drop: [ALL]                       # 리눅스 권한 모두 버림 (1024 이상 포트만 씀)
    security_opt: ["no-new-privileges:true"]
    volumes:
      - /volume1/camera-data:/data
      - /volume1/camera-recordings:/recordings
      - ipc:/ipc
    depends_on:
      - go2rtc

  # 카메라 영상을 다루는 FFmpeg 작업. DB와 비밀 키(/data)를 붙이지 않습니다. [초안]
  recorder:
    image: ghcr.io/eternalteach/in-house-camera:0.1.0   # camserver와 같은 버전
    container_name: recorder
    command: ["worker", "record"]
    restart: unless-stopped
    network_mode: host
    user: "1027:100"
    environment:
      TZ: Asia/Seoul
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    volumes:
      - /volume1/camera-recordings:/recordings
      - ipc:/ipc
    depends_on:
      - camserver

  motion:
    image: ghcr.io/eternalteach/in-house-camera:0.1.0   # camserver와 같은 버전
    container_name: motion
    command: ["worker", "motion"]
    restart: unless-stopped
    network_mode: host
    user: "1027:100"
    environment:
      TZ: Asia/Seoul
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    volumes:
      - ipc:/ipc
    depends_on:
      - camserver

  go2rtc:
    image: alexxit/go2rtc:1.11.0           # [초안] PoC에서 확정. 1.9.12보다 낮은 버전은 쓰지 마세요
    container_name: go2rtc
    restart: unless-stopped
    network_mode: host
    user: "1027:100"
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    environment:
      TZ: Asia/Seoul
    # 두 번째 -config(한 줄 설정)가 설정 파일보다 우선합니다. 관리 API와 내부 RTSP를
    # NAS 안(127.0.0.1)에만 열고, 쓰는 기능과 실행할 수 있는 프로그램을 제한합니다.
    # 1.9.12보다 낮은 버전은 이 제한을 경고 없이 무시합니다.
    # 이 줄은 지우거나 고치지 마세요. [초안] 허용 경로는 구현하면서 확정
    command:
      - go2rtc
      - -config
      - /config/go2rtc.yaml
      - -config
      - '{"app":{"modules":["api","ws","http","rtsp","webrtc","mp4","mjpeg","exec","ffmpeg"]},"api":{"listen":"127.0.0.1:1984","allow_paths":["/api","/api/streams","/api/webrtc","/api/ws","/api/frame.jpeg"]},"rtsp":{"listen":"127.0.0.1:8554"},"webrtc":{"listen":":8555","ice_servers":[],"filters":{"networks":["udp4","tcp4"]}},"exec":{"allow_paths":["ffmpeg"]}}'
    tmpfs:                                # 카메라 비밀번호가 든 설정을 디스크에 남기지 않음
      - /config:mode=0700,uid=1027,gid=100

  # ── 앱 관리 WireGuard 모드를 쓸 때만 아래 주석(#)을 풉니다 ──
  # wireguard:
  #   image: <PoC에서 결정>                 # [초안]
  #   container_name: wireguard
  #   restart: unless-stopped
  #   network_mode: host
  #   cap_drop: [ALL]                       # 네트워크 권한 하나만 남기고 모두 버림
  #   cap_add:
  #     - NET_ADMIN
  #   security_opt: ["no-new-privileges:true"]
  #   devices:
  #     - /dev/net/tun:/dev/net/tun
  #   volumes:
  #     - /volume1/camera-data/wireguard:/config:ro

volumes:
  ipc:                                    # 컨테이너끼리 이야기하는 소켓. 메모리에만 있음
    driver: local
    driver_opts:
      type: tmpfs
      device: tmpfs
      o: "uid=1027,gid=100,mode=0700,size=16m"
```

> `/volume1/camera-data/wireguard` 폴더는 3-4단계에서 미리 만들어 둡니다. 없는 경로를 마운트하면 Docker가 root 소유로 만들어 버려 권한 오류가 날 수 있습니다.
>
> go2rtc의 `command:` 줄은 보안 설정입니다. 이 줄이 없으면 go2rtc가 관리 API를 집 안 모든 기기에 열고, 그 API로 NAS에서 명령을 실행할 수 있게 됩니다. **go2rtc를 1.9.12보다 낮은 버전으로 되돌리지 마세요.** 그 전 버전은 이 줄의 제한을 무시합니다(설계 문서 6.2).

---

## 7. Container Manager에서 시작

1. **Container Manager > 프로젝트 > 생성**
2. 프로젝트 이름: `in-house-camera`
3. 경로: `/volume1/docker/in-house-camera` 선택
4. 소스: **docker-compose.yml 만들기**를 고르고 6-2의 내용을 붙여 넣습니다.
5. 웹 포털 설정은 건너뜁니다. (Web Station으로 내보내지 않습니다)
6. **완료**를 누르면 이미지를 받고 컨테이너를 시작합니다.
7. **프로젝트 > in-house-camera > 컨테이너**에서 `camserver`, `recorder`, `motion`, `go2rtc`가 "실행 중"인지 봅니다.

### 첫 실행 코드 확인 **[초안]**

camserver는 첫 실행 때 3-5의 파일로 인증서를 받습니다(1~2분). **컨테이너 > camserver > 로그**에서 다음을 찾습니다.

- `certificate ready:` 뒤에 접속할 주소가 나옵니다. 예: `https://myhome-cam.duckdns.org:8443`
- `setup code:` 뒤에 설치 마법사용 일회용 코드가 나옵니다. 인증서가 준비된 뒤에만 나옵니다.
- `certificate failed:`가 나오면 이름이나 토큰이 틀린 것입니다. `tls.conf`를 고쳐 다시 올리고 camserver를 다시 시작합니다.
- `mode=private_ca`를 골랐다면 `ca fingerprint:` 뒤의 지문을 적어 둡니다. 8단계에서 씁니다.

---

## 8. 첫 접속과 설치 마법사

1. 같은 집 Wi-Fi의 PC나 휴대폰 브라우저에서 로그에 나온 주소(예: `https://myhome-cam.duckdns.org:8443`)로 접속합니다.
2. **인증서 경고가 없어야 합니다. 경고가 나오면 아무것도 입력하지 말고 멈추세요.** 주소를 잘못 넣었거나 같은 망에서 누군가 끼어든 것일 수 있습니다.
   - 주소가 아예 안 열리면 공유기가 내부 주소를 가리키는 이름을 막는 경우(DNS 재바인딩 보호)일 수 있으니 공유기 설정에서 이 이름을 허용합니다.
   - `https://192.168.0.10:8443`처럼 IP로 열면 할 일 안내만 나오고 입력은 받지 않습니다.
   - `mode=private_ca`를 골랐다면 IP로 연 안내 화면에서 CA 인증서를 받아, 지문이 7단계 로그의 값과 같은지 확인한 뒤 설치하고 다시 접속합니다. 그 뒤에는 경고가 없어야 합니다.
3. 설치 마법사 **[초안]**
   1. 첫 실행 코드 입력
   2. 소유자 아이디와 비밀번호 만들기
   3. 2단계 인증 등록(패스키 또는 OTP 앱)과 복구 코드 보관. 패스키는 인증서 방식 A, B처럼 이름으로 접속할 때만 됩니다.
   4. 네트워크 구성 점검 (구성 A·B·C)
   5. 외부 접속 방식 고르기 (아래 9단계)
   6. 녹화 최대 용량 정하기. 볼륨 여유 공간이 함께 보입니다.
   7. 백업 암호 정하기 (12단계). 이 암호는 NAS 밖에 따로 적어 둡니다.
   8. 보안 점검 결과 확인

### 카메라 폰 추가 **[초안]**

남는 안드로이드 폰은 먼저 **공장 초기화**하고, Google 계정 없이 시작합니다. 화면 잠금이 없는 폰은 집어 든 사람이 저장된 Wi-Fi 비밀번호를 볼 수 있어서, 카메라 앱만 열리는 **전용 모드**를 권장합니다(설계 문서 5.3).

**전용 모드 (권장, PC와 USB 케이블 필요)**

1. PC 브라우저로 관리자 화면(정식 인증서 주소)에 로그인해 **카메라 관리 > 휴대폰 카메라 추가**에서 APK를 받습니다. 인증서 경고가 뜨면 받지 않습니다.
2. PC에 Google의 Android SDK Platform-Tools(ADB)를 설치합니다.
3. 폰의 개발자 옵션에서 USB 디버깅을 켜고 PC에 연결한 뒤 아래를 실행합니다. 정확한 이름은 앱이 나오면 확정합니다.

   ```sh
   adb install in-house-camera-agent.apk
   adb shell dpm set-device-owner <앱 이름>/<관리자 구성 요소>
   ```

   계정이 하나라도 등록된 폰에서는 두 번째 명령이 실패합니다. 공장 초기화부터 다시 합니다.
4. 폰을 카메라 망 Wi-Fi에 연결하고 앱을 엽니다. 관리자 화면의 페어링 QR을 찍습니다.
5. 앱에서 **전용 모드 켜기**를 누릅니다. USB 디버깅과 설정 화면이 함께 막힙니다. 홈 버튼을 눌러도 앱에 머무는지 확인합니다.

**단순 설치 (PC 없이)**

1. 폰을 기존 Wi-Fi에 연결하고, 관리자 화면의 QR로 APK를 받아 설치합니다. 인증서 경고가 뜨면 설치하지 않습니다.
2. 폰의 Wi-Fi 설정에서 **기존 Wi-Fi를 지우고** 카메라 망 Wi-Fi에 연결합니다. "출처를 알 수 없는 앱 설치" 허용도 끕니다.
3. 앱을 기본 홈 앱으로 정하고 페어링 QR을 찍습니다.
4. 이 폰은 집어 든 사람이 카메라 망 Wi-Fi 비밀번호를 볼 수 있습니다. 현관 밖이나 손님이 드나드는 곳에는 두지 마세요.

**폰을 잃어버렸을 때:** 관리자 화면에서 그 폰을 삭제하고, 카메라 망 Wi-Fi 비밀번호를 바꾸고, 폰에 WireGuard를 썼다면 그 접속도 지웁니다.

---

## 9. 외부 접속 설정 (둘 중 하나)

### 9-A. 공유기 WireGuard 모드 (이미 공유기에서 WireGuard를 쓰는 경우)

앱은 터널이나 키를 관리하지 않습니다. **카메라로 쓰는 폰에는 이 모드의 WireGuard 접속을 넣지 마세요.** 폰에서 키를 꺼내면 집 안 망 전체에 들어올 수 있습니다(설계 문서 7.1 구성 B). 공유기에서 다음을 확인합니다.

1. **휴대폰·PC마다 연결(피어)을 따로 만듭니다.** 한 설정을 여러 기기가 함께 쓰지 않습니다. 잃어버리면 그 하나만 지우면 됩니다.
2. 연결 설정의 **허용 주소(Allowed IPs)** 는 NAS 주소 하나(`192.168.0.10/32`)로 두면 다른 인터넷 사용이 터널을 지나지 않아 편합니다. 다만 이것은 **보안 장치가 아닙니다.** 휴대폰을 손에 넣은 사람은 이 값을 고쳐 집 안 다른 기기로 들어올 수 있습니다. 공유기에 "VPN 사용자의 내부망 접근 제한" 같은 방화벽 기능이 있으면 NAS 주소만 허용하도록 켜고, 없으면 휴대폰을 잃어버렸을 때 공유기에서 그 연결을 **바로 지우는 것**이 가장 중요한 대응입니다.
3. **ipTIME 공유기 [확인 안 됨]:** WireGuard VPN 서버 설정의 내부 통신 옵션에 **"VPN 클라이언트 IP 사용"** 같은 항목이 있으면 켜는 것을 확인해 보세요. 켜져 있으면 NAS가 WireGuard로 들어온 접속을 공유기 주소가 아닌 VPN 주소로 보게 되어, 앱이 외부 접속을 구분할 수 있습니다. 메뉴 이름과 동작은 펌웨어마다 다를 수 있어 아직 확인하지 않았습니다.
4. 앱의 **설정 > 외부 접속**에서 "공유기 모드"를 고르고, 공유기의 WireGuard 주소 대역(예: `10.6.0.0/24`)을 입력합니다.
5. 휴대폰을 LTE로 바꾸고 WireGuard를 켠 뒤 **구분 시험** 버튼을 눌러 "외부 접속으로 인식됨"이 나오는지 봅니다. **[초안]**
   - "내부 접속으로 인식됨"이 나오면 공유기가 주소를 바꿔 넘기고 있는 것입니다. 3번 옵션을 확인하거나, 구분 없이 써도 됩니다(접근 기록에 외부/내부 구분만 빠짐).

- **자동 연결:** 아이폰 WireGuard 앱은 "주문형 활성화(On-Demand)"에서 집 Wi-Fi 이름을 예외로 넣으면 밖에서만 자동으로 연결됩니다. 안드로이드 WireGuard 앱에는 Wi-Fi 이름별 자동 연결이 없어서, 밖에 나갈 때 직접 켜거나 터널을 늘 켜 둡니다(늘 켜 두면 집에서도 공유기를 한 번 돌아 들어옵니다).

### 9-B. 앱 관리 WireGuard 모드

0. **TUN 장치 준비 [확인 필요]:** DSM 7은 부팅 때 TUN 모듈을 올리지 않는 경우가 많습니다. **제어판 > 작업 스케줄러 > 생성 > 트리거된 작업 > 사용자 정의 스크립트**, 사용자 **root**, 이벤트 **부트업**, 스크립트:

   ```sh
   insmod /lib/modules/tun.ko 2>/dev/null; [ -e /dev/net/tun ] || { mkdir -p /dev/net; mknod /dev/net/tun c 10 200; }
   ```

   저장한 뒤 한 번 **실행**합니다. 모델과 DSM 버전마다 다를 수 있어 PoC에서 확인한 뒤 확정합니다.
1. 6-2 compose 파일의 `wireguard` 부분 주석(#)을 풀고, Container Manager에서 프로젝트를 **중지 > 빌드(또는 다시 시작)** 합니다.
2. 공유기에서 **포트 포워딩**: 외부 UDP `51820` → `192.168.0.10`의 UDP `51820`. 이것 말고는 아무 포트도 포워딩하지 않습니다.
3. 앱의 **설정 > 외부 접속**에서 "앱 관리 모드"를 고르고 외부 주소(DDNS 이름, 예: `내이름.synology.me`)를 입력합니다. 인증서용 DuckDNS 이름은 NAS의 **내부** 주소를 가리키므로 여기에 쓰면 안 됩니다. 외부 주소는 공유기 바깥 주소를 가리키는 별도 이름입니다.
4. **외부 접속 > 단말 추가**를 누르면 QR 코드가 나옵니다. 휴대폰에 **WireGuard 공식 앱**(App Store / Play 스토어, 무료)을 설치하고 QR을 찍습니다. QR은 한 번만 보입니다.
5. 자동 연결은 9-A의 "자동 연결"과 같습니다.
6. 이 모드에서는 터널로 들어온 기기가 집 안 다른 기기는 물론 NAS의 DSM 화면과 파일 공유에도 닿지 않고 앱 포트(8443, 8555)만 쓰도록 서버가 막습니다(설계 문서 7.2). 설정 화면의 보안 점검에서 "터널 차단: 정상"인지 확인합니다. **[초안]**
7. 직접 확인: 휴대폰을 LTE로 바꾸고 WireGuard를 켠 뒤 `https://192.168.0.10:5001`이 **열리지 않아야** 합니다.

> 외부 DDNS 이름이 없다면 **제어판 > 외부 액세스 > DDNS**에서 시놀로지 무료 DDNS(`*.synology.me`)를 만들 수 있습니다. **QuickConnect는 켜지 마세요.** (보안 검토 7.7 ⑥)

---

## 10. DSM 보안 설정 점검

1. **제어판 > 외부 액세스 > QuickConnect: 끔**
2. **제어판 > 외부 액세스 > 라우터 구성:** 자동 포트 포워딩(UPnP) 끔
3. **제어판 > 보안 > 계정:** 관리자 계정 2단계 인증 켬, 기본 `admin` 계정 비활성화
4. **제어판 > 보안 > 방화벽: 켬**, 규칙 예시 **[초안]**

   | 순서 | 포트 | 출발지 | 동작 |
   |------|------|--------|------|
   | 1 | DSM 관리 (5000/5001) | 관리자 PC 주소 | 허용 |
   | 2 | 8443/TCP, 8555/TCP·UDP | 기존 망 `192.168.0.0/24`, WireGuard 대역(공유기 모드: 공유기의 VPN 대역, 앱 관리 모드: 앱이 보여 주는 대역) | 허용 |
   | 3 | 8443/TCP, 8555/TCP·UDP, 123/UDP(시간), ONVIF 검색 응답 포트(설정 화면에 표시) | 카메라 망 `192.168.50.0/24` | 허용 |
   | 4 | 51820/UDP (앱 관리 모드만) | 전체 | 허용 |

   - 규칙 목록 아래의 **"일치하는 규칙이 없으면: 액세스 거부"** 를 고릅니다. 시놀로지는 "나머지 모두 거부"를 규칙이 아니라 이 옵션으로 정합니다.
   - Hyper Backup으로 다른 NAS에 백업하거나 별도 서버가 녹화를 보내는 경우(B안, SMB 445/TCP를 서버 IP에서만)처럼 다른 서비스를 쓰고 있다면, 그 포트와 출발지도 규칙에 넣어야 합니다.
   - 방화벽을 켠 뒤 ONVIF 자동 검색에 카메라가 안 보이면 3번 규칙의 검색 응답 포트를 확인합니다. 안 되면 RTSP 주소 직접 입력으로 등록할 수 있습니다.

   > 방화벽을 켜기 전에 1번 규칙이 맞는지 꼭 확인하세요. 잘못하면 DSM 화면에 들어가지 못할 수 있습니다.
5. **외부 포트 검사:** 집 밖 회선(LTE)에서 IPv4와 IPv6를 모두 검사해 WireGuard 포트 말고 열린 것이 없는지 확인합니다. IPv6 주소가 NAS에 남아 있으면 5단계 10번을 다시 확인합니다.
6. **설치가 끝났으면** 제어판 > 공유 폴더 > `camera-data` > 편집 > 권한에서 내 관리자 계정의 권한을 **접근 금지**로 되돌립니다(3-1). 업데이트 때 compose 파일은 `docker` 폴더에 있으므로 이 권한이 필요 없습니다.

---

## 11. 업데이트 **[초안]**

1. 업데이트 전에 12단계 백업이 최근에 되었는지 확인합니다.
2. compose 파일의 이미지 태그를 새 버전으로 바꿉니다. `camserver`, `recorder`, `motion`은 **같은 버전**으로 맞춥니다. 예: `in-house-camera:0.1.0` → `0.2.0`. (`latest`는 쓰지 않습니다. 언제 바뀌었는지 알 수 없기 때문입니다)
3. **Container Manager > 프로젝트 > in-house-camera > 작업 > 중지**, 그다음 **빌드**를 누르면 새 이미지를 받아 다시 시작합니다.
4. camserver는 시작할 때 DB 구조를 자동으로 고치고, 그 전에 `camera-data/backups/`에 자동 백업을 만듭니다.
5. 문제가 생기면 이미지 태그를 이전 버전으로 되돌리고, 13단계 복원을 합니다.

---

## 12. 백업

| 무엇 | 백업 | 방법 |
|------|------|------|
| `camera-data` (단, `logs/` 제외) | **필수** | Hyper Backup. 복원에 쓰는 것은 그 안의 `backups/` 파일 |
| `camera-recordings` | 하지 않음 | 설계 결정 |

1. **Hyper Backup > 백업 작업 생성**, 대상은 외장 USB 디스크나 다른 NAS
2. 폴더: `camera-data` 선택, `logs` 하위 폴더 제외
3. **클라이언트 측 암호화: 켬.** `secrets/`에 암호화 키가 들어 있어서, 백업이 암호화되지 않으면 백업을 가진 사람이 카메라 비밀번호를 풀 수 있습니다. 암호화 비밀번호는 따로 안전하게 보관합니다.
4. 일정: 매일 새벽

camserver는 매일 DB, `secrets/`, 설정을 묶어 **백업 암호**(설치 마법사에서 정함)로 암호화한 파일을 `camera-data/backups/`에 만듭니다. 실행 중인 DB 파일을 그대로 복사한 사본은 깨져 있을 수 있으므로, 복원할 때는 이 `backups/` 파일을 씁니다. 같은 NAS 안이라 디스크 고장에는 소용이 없으니 Hyper Backup으로 바깥에 꼭 복사하세요. 백업 암호를 잃으면 이 파일로 복원할 수 없습니다.

---

## 13. 복원

새 NAS나 초기화한 NAS에 복원하는 순서입니다.

1. 1~4단계를 다시 합니다. **`camsvc`의 UID/GID가 예전과 다를 수 있으니** 새로 확인합니다.
2. Hyper Backup으로 `camera-data`를 같은 경로에 복원합니다.
3. 복원한 폴더의 권한을 3-1 표처럼 다시 줍니다. (복원하면 권한이 바뀔 수 있습니다)
4. compose 파일(`docker/in-house-camera`)을 다시 만들고 `user:` 값을 새 UID/GID로 고칩니다.
5. 프로젝트를 시작하면 camserver가 `backups/`의 가장 최근 파일로 복원할지 묻습니다. 백업 암호를 넣습니다. **[초안]**
6. 녹화 폴더:
   - **기존 녹화 폴더가 그대로 있으면** 표시 파일(`.in-house-camera-id`)이 맞아 이어서 씁니다. 백업 뒤에 생긴 녹화는 하루 한 번 점검 때 목록에 다시 들어갑니다(지우지 않음).
   - **녹화 폴더가 새 것이면** camserver가 녹화를 멈추고 "녹화 폴더가 바뀌었음"을 알립니다. 설정 화면에서 "이 폴더로 새로 시작"을 누르면 예전 녹화 목록을 정리하고 새로 녹화합니다.
7. 앱 관리 모드였다면 `wireguard/`가 복원되어 단말을 다시 등록할 필요가 없습니다.

---

## 14. 문제 해결

| 증상 | 원인 | 해결 |
|------|------|------|
| 로그에 `permission denied` 또는 `cannot write /data` | `user:`의 UID/GID가 `camsvc`와 다름, 또는 공유 폴더 권한에 `camsvc` 읽기/쓰기가 없음 | 4단계로 UID/GID 다시 확인, 3단계 권한 확인 |
| 로그에 `operation not permitted` (chmod/chown) | 시놀로지 공유 폴더는 ACL을 써서 컨테이너가 권한을 바꿀 수 없음 | 컨테이너가 권한을 바꾸지 않아도 되게 DSM에서 `camsvc` 읽기/쓰기를 줌. 하위 폴더를 직접 만들었다면 지우고 camserver가 만들게 둠 |
| `wireguard` 폴더가 root 소유로 생김 | 없는 경로를 마운트해 Docker가 root로 만듦 | 컨테이너 중지, 그 폴더 삭제, File Station으로 다시 만든 뒤 시작 |
| `no such file or directory` (마운트) | 경로 오타, 볼륨 번호 다름(`volume2` 등) | File Station 속성에서 실제 경로 확인 |
| `address already in use` / `bind: port is already allocated` | DSM이나 다른 패키지가 같은 포트 사용 (443, 80 등) | `CAMSERVER_HTTPS_PORT`를 8443 등 빈 포트로 |
| 화면은 열리는데 영상이 검정 화면 | WebRTC 포트(8555) 막힘, 또는 주소를 잘못 알림 | DSM 방화벽 8555/TCP·UDP 허용, `CAMSERVER_ADMIN_LISTEN`이 실제 NAS 주소인지 확인 |
| ONVIF 검색에 카메라가 안 보임 | host 네트워크가 아님, 카메라 망 연결 안 됨 | compose의 `network_mode: host` 확인, 5단계 LAN 2 설정 확인 |
| 녹화를 지웠는데 공간이 안 늘어남 | 휴지통이나 스냅샷이 붙잡음 | 3-2의 휴지통 끔, 스냅샷 대상에서 제외 |
| 녹화가 갑자기 멈추고 "공간 부족" 알림 | 공유 폴더 할당량이 앱 최대 용량보다 작음 | 할당량을 앱 최대 용량보다 크게 하거나 앱 최대 용량을 줄임 |
| 시간이 9시간 어긋남 | 시간대 미설정 | 모든 컨테이너에 `TZ: Asia/Seoul` |
| WireGuard 컨테이너가 바로 멈춤 | `/dev/net/tun` 없음, 권한 부족 | 9-B의 0번(TUN 준비) 작업을 실행했는지 확인. **[초안]** PoC에서 DSM별 해결법 확인 후 보완 |
| 녹화가 멈추고 "녹화 폴더 확인" 알림 | 녹화 폴더 맨 위의 `.in-house-camera-id`가 없거나 다른 폴더가 붙음 | 경로와 공유 폴더 확인. 새 폴더가 맞으면 설정 화면에서 "이 폴더로 새로 시작" |
| ONVIF 검색은 되는데 움직임 알림이 안 옴, 또는 카메라 인증 실패 | 카메라 시계가 어긋남 | 5단계 8번(NAS 시간 서버)과 카메라의 시간 서버 설정 확인 |
| 카메라 앱이 "서버 확인 실패"로 연결되지 않음 | 서버 인증서가 바뀌었는데 앱이 새 지문을 받지 못함 | 관리자 화면에서 그 폰을 다시 페어링 **[초안]** |
| 첫 실행 코드가 로그에 없음 | 인증서가 아직 준비되지 않음 (`certificate failed:` 확인), 또는 로그가 넘어감 | `tls.conf`의 이름과 토큰을 고쳐 다시 올림 |
| "go2rtc 버전이 낮음" 알림이 뜨고 카메라가 연결되지 않음 | go2rtc가 1.9.12보다 낮음 | compose의 go2rtc 태그를 6-2의 버전으로 |
| 카메라 등록 때 "허용하지 않는 주소" | 카메라 주소가 `CAMSERVER_CAMERA_SUBNETS` 밖이거나 NAS 자신의 주소 | 카메라 주소와 이 값을 확인 |
| 첫 실행 코드를 다시 보고 싶음 | 로그가 넘어감 | camserver 컨테이너를 다시 시작하면 설치 마법사가 끝나기 전(소유자 2단계 인증 등록 전)까지는 코드를 다시 출력 **[초안]** |
