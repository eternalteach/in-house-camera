# 시놀로지 NAS 설치 안내 (초안)

> **초안입니다.** 아직 앱 코드가 없어서, 이미지 이름, 환경 변수 이름, 첫 실행 화면처럼 코드에 달린 부분은 바뀔 수 있습니다. 그런 부분은 **[초안]** 으로 표시했습니다. 시놀로지 DSM 메뉴 이름은 DSM 7.2 한국어 화면 기준이며, 버전에 따라 조금 다를 수 있습니다.
>
> 설계 배경은 [설계 문서 10.5절](../design.md#105-컨테이너-구성과-마운트-경로)을 참고하세요.

---

## 0. 시작하기 전에

| 확인할 것 | 어디서 | 필요한 이유 |
|-----------|--------|-------------|
| DSM 7.2 이상 | 제어판 > 정보 센터 | Container Manager가 필요 |
| 패키지 센터에 Container Manager가 있는지 | 패키지 센터에서 검색 | 없으면 이 NAS에는 설치할 수 없음 (리눅스 안내서의 별도 서버 방식 사용) |
| NAS 내부 IP 고정 | 공유기의 "DHCP 고정 할당" 또는 제어판 > 네트워크 | IP가 바뀌면 접속 주소와 설정이 깨짐 |
| 랜 포트 개수 | 제어판 > 네트워크 > 네트워크 인터페이스 | 2개면 카메라 전용 망(구성 A)을 만들 수 있음 |
| 녹화용 여유 공간 | 저장소 관리자 | 녹화 최대 용량을 정할 때 필요 |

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
| 권한 | `camsvc`: **읽기/쓰기**, 그 밖의 사용자와 그룹: **접근 금지** (관리자 본인 계정은 백업·복원 때만 잠깐 읽기 권한을 주는 것을 권장) |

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

랜 포트가 2개일 때만 해당합니다. 1개면 [설계 문서 7.1](../design.md#71-네트워크-분리-공유기만-있는-환경)의 구성 B나 C를 보세요.

1. 남는 저가 공유기(또는 AP)를 하나 준비합니다. **인터넷(WAN) 선은 꽂지 않습니다.**
2. 그 공유기의 내부 주소 대역을 기존 망과 다르게 설정합니다. 예: 공유기 `192.168.50.1`, DHCP `192.168.50.100~199`.
3. 카메라용 Wi-Fi 이름과 **기존 Wi-Fi와 다른 긴 비밀번호**를 설정합니다. 지원하면 **WPA3만** 켭니다.
4. NAS 랜 포트 2를 이 공유기의 LAN 포트에 연결합니다.
5. **제어판 > 네트워크 > 네트워크 인터페이스 > LAN 2 > 편집**
   - 수동 구성, IP `192.168.50.2`, 서브넷 `255.255.255.0`
   - **기본 게이트웨이는 비워 둡니다.** (채우면 NAS의 인터넷 경로가 꼬일 수 있습니다)
6. **제어판 > 네트워크 > 일반**에서 기본 게이트웨이가 랜 포트 1(기존 공유기)로 되어 있는지 확인합니다.
7. 카메라와 카메라용 휴대폰을 이 카메라 망에 연결합니다. (카메라 첫 설정에 인터넷이 필요하면 그때만 잠시 WAN을 꽂았다가 뺍니다)

---

## 6. compose 파일 만들기

### 6-1. 프로젝트 폴더

File Station에서 `camera-data` 안에 `compose` 폴더를 만듭니다. → `/volume1/camera-data/compose`

### 6-2. docker-compose.yml **[초안]**

아래에서 `1027:100`은 4단계에서 확인한 `UID:GID`로, 주소는 내 NAS 주소로 바꿉니다. **마운트 줄(`volumes:`)의 왼쪽은 NAS 경로, 오른쪽은 컨테이너 안 경로입니다. 오른쪽은 바꾸지 마세요.**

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
      CAMSERVER_GO2RTC_URL: http://127.0.0.1:1984
      CAMSERVER_LOG_LEVEL: info
    volumes:
      - /volume1/camera-data:/data
      - /volume1/camera-recordings:/recordings
    depends_on:
      - go2rtc

  go2rtc:
    image: alexxit/go2rtc:1.9.9            # [초안] PoC에서 확정한 버전으로 고정
    container_name: go2rtc
    restart: unless-stopped
    network_mode: host
    user: "1027:100"
    environment:
      TZ: Asia/Seoul
    volumes:
      - /volume1/camera-data/go2rtc:/config

  # ── 앱 관리 WireGuard 모드를 쓸 때만 아래 주석(#)을 풉니다 ──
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
  #     - /volume1/camera-data/wireguard:/config
```

> `/volume1/camera-data/go2rtc`와 `/volume1/camera-data/wireguard` 폴더는 미리 만들어 두세요. 없는 경로를 마운트하면 Docker가 root 소유로 만들어 버려 권한 오류가 날 수 있습니다.

---

## 7. Container Manager에서 시작

1. **Container Manager > 프로젝트 > 생성**
2. 프로젝트 이름: `in-house-camera`
3. 경로: `/volume1/camera-data/compose` 선택
4. 소스: **docker-compose.yml 만들기**를 고르고 6-2의 내용을 붙여 넣습니다.
5. 웹 포털 설정은 건너뜁니다. (Web Station으로 내보내지 않습니다)
6. **완료**를 누르면 이미지를 받고 컨테이너를 시작합니다.
7. **프로젝트 > in-house-camera > 컨테이너**에서 `camserver`와 `go2rtc`가 "실행 중"인지 봅니다.

### 첫 실행 코드 확인 **[초안]**

camserver는 첫 실행 때 설치 마법사용 일회용 코드를 로그에 한 번 출력합니다.

- **컨테이너 > camserver > 로그**에서 `setup code:`로 시작하는 줄을 찾습니다.

---

## 8. 첫 접속과 설치 마법사

1. 같은 집 Wi-Fi의 PC나 휴대폰 브라우저에서 `https://192.168.0.10:8443`에 접속합니다.
2. 처음에는 인증서 경고가 나옵니다. 아직 인증서를 정하지 않아서 그렇습니다. 주소가 내 NAS 주소인지 확인하고 진행합니다.
3. 설치 마법사 **[초안]**
   1. 첫 실행 코드 입력
   2. 소유자 계정 만들기, 2단계 인증 등록(패스키 또는 OTP 앱)
   3. 인증서 방식 고르기 (보유 도메인 / 무료 DDNS 이름 / 자체 인증기관). 자체 인증기관이면 휴대폰마다 CA 인증서 설치 안내가 나옵니다.
   4. 네트워크 구성 점검 (구성 A·B·C)
   5. 외부 접속 방식 고르기 (아래 9단계)
   6. 녹화 최대 용량 정하기. 볼륨 여유 공간이 함께 보입니다.
4. 마법사가 끝나면 새 인증서가 적용된 주소로 다시 접속합니다.

---

## 9. 외부 접속 설정 (둘 중 하나)

### 9-A. 공유기 WireGuard 모드 (이미 공유기에서 WireGuard를 쓰는 경우)

앱은 터널이나 키를 관리하지 않습니다. 공유기에서 다음을 확인합니다.

1. **휴대폰·PC마다 연결(피어)을 따로 만듭니다.** 한 설정을 여러 기기가 함께 쓰지 않습니다. 잃어버리면 그 하나만 지우면 됩니다.
2. 공유기가 연결별 **허용 주소(Allowed IPs)** 를 정할 수 있으면 NAS 주소 하나(`192.168.0.10/32`)만 허용합니다.
3. **ipTIME 공유기 [확인 안 됨]:** WireGuard VPN 서버 설정의 내부 통신 옵션에 **"VPN 클라이언트 IP 사용"** 같은 항목이 있으면 켜는 것을 확인해 보세요. 켜져 있으면 NAS가 WireGuard로 들어온 접속을 공유기 주소가 아닌 VPN 주소로 보게 되어, 앱이 외부 접속을 구분할 수 있습니다. 메뉴 이름과 동작은 펌웨어마다 다를 수 있어 아직 확인하지 않았습니다.
4. 앱의 **설정 > 외부 접속**에서 "공유기 모드"를 고르고, 공유기의 WireGuard 주소 대역(예: `10.6.0.0/24`)을 입력합니다.
5. 휴대폰을 LTE로 바꾸고 WireGuard를 켠 뒤 **구분 시험** 버튼을 눌러 "외부 접속으로 인식됨"이 나오는지 봅니다. **[초안]**
   - "내부 접속으로 인식됨"이 나오면 공유기가 주소를 바꿔 넘기고 있는 것입니다. 3번 옵션을 확인하거나, 구분 없이 써도 됩니다(접근 기록에 외부/내부 구분만 빠짐).

### 9-B. 앱 관리 WireGuard 모드

1. 6-2 compose 파일의 `wireguard` 부분 주석(#)을 풀고, Container Manager에서 프로젝트를 **중지 > 빌드(또는 다시 시작)** 합니다.
2. 공유기에서 **포트 포워딩**: 외부 UDP `51820` → `192.168.0.10`의 UDP `51820`. 이것 말고는 아무 포트도 포워딩하지 않습니다.
3. 앱의 **설정 > 외부 접속**에서 "앱 관리 모드"를 고르고 외부 주소(DDNS 이름, 예: `내이름.synology.me`)를 입력합니다.
4. **외부 접속 > 단말 추가**를 누르면 QR 코드가 나옵니다. 휴대폰에 **WireGuard 공식 앱**(App Store / Play 스토어, 무료)을 설치하고 QR을 찍습니다. QR은 한 번만 보입니다.
5. WireGuard 앱에서 "자동 연결(On-Demand)"을 켜고, 집 Wi-Fi 이름을 예외로 넣으면 밖에서만 자동으로 연결됩니다.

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
   | 2 | 8443/TCP, 8555/TCP·UDP | 기존 망 `192.168.0.0/24`, WireGuard 대역 | 허용 |
   | 3 | 8443/TCP, 8555/TCP·UDP | 카메라 망 `192.168.50.0/24` (휴대폰 카메라 송출) | 허용 |
   | 4 | 51820/UDP (앱 관리 모드만) | 전체 | 허용 |
   | 5 | 그 밖의 모든 포트 | 전체 | **거부** |

   > 방화벽을 켜기 전에 1번 규칙이 맞는지 꼭 확인하세요. 잘못하면 DSM 화면에 들어가지 못할 수 있습니다.

---

## 11. 업데이트 **[초안]**

1. 업데이트 전에 12단계 백업이 최근에 되었는지 확인합니다.
2. compose 파일의 이미지 태그를 새 버전으로 바꿉니다. 예: `in-house-camera:0.1.0` → `0.2.0`. (`latest`는 쓰지 않습니다. 언제 바뀌었는지 알 수 없기 때문입니다)
3. **Container Manager > 프로젝트 > in-house-camera > 작업 > 중지**, 그다음 **빌드**를 누르면 새 이미지를 받아 다시 시작합니다.
4. camserver는 시작할 때 DB 구조를 자동으로 고치고, 그 전에 `camera-data/backups/`에 자동 백업을 만듭니다.
5. 문제가 생기면 이미지 태그를 이전 버전으로 되돌리고, 13단계 복원을 합니다.

---

## 12. 백업

| 무엇 | 백업 | 방법 |
|------|------|------|
| `camera-data` (단, `logs/`, `go2rtc/` 제외) | **필수** | Hyper Backup |
| `camera-recordings` | 하지 않음 | 설계 결정 |

1. **Hyper Backup > 백업 작업 생성**, 대상은 외장 USB 디스크나 다른 NAS
2. 폴더: `camera-data` 선택, `logs`, `go2rtc` 하위 폴더 제외
3. **클라이언트 측 암호화: 켬.** `secrets/`에 암호화 키가 들어 있어서, 백업이 암호화되지 않으면 백업을 가진 사람이 카메라 비밀번호를 풀 수 있습니다. 암호화 비밀번호는 따로 안전하게 보관합니다.
4. 일정: 매일 새벽

camserver도 매일 DB 백업을 `camera-data/backups/`에 만들지만, 같은 NAS 안이라 디스크 고장에는 소용이 없습니다. Hyper Backup으로 바깥에 꼭 복사하세요.

---

## 13. 복원

새 NAS나 초기화한 NAS에 복원하는 순서입니다.

1. 1~4단계를 다시 합니다. **`camsvc`의 UID/GID가 예전과 다를 수 있으니** 새로 확인합니다.
2. Hyper Backup으로 `camera-data`를 같은 경로에 복원합니다.
3. 복원한 폴더의 권한을 3-1 표처럼 다시 줍니다. (복원하면 권한이 바뀔 수 있습니다)
4. compose 파일의 `user:` 값을 새 UID/GID로 고칩니다.
5. 프로젝트를 시작합니다. 녹화 폴더가 비어 있으면 camserver가 녹화 목록을 정리하고 새로 녹화합니다.
6. 앱 관리 모드였다면 `wireguard/`가 복원되어 단말을 다시 등록할 필요가 없습니다.

---

## 14. 문제 해결

| 증상 | 원인 | 해결 |
|------|------|------|
| 로그에 `permission denied` 또는 `cannot write /data` | `user:`의 UID/GID가 `camsvc`와 다름, 또는 공유 폴더 권한에 `camsvc` 읽기/쓰기가 없음 | 4단계로 UID/GID 다시 확인, 3단계 권한 확인 |
| 로그에 `operation not permitted` (chmod/chown) | 시놀로지 공유 폴더는 ACL을 써서 컨테이너가 권한을 바꿀 수 없음 | 컨테이너가 권한을 바꾸지 않아도 되게 DSM에서 `camsvc` 읽기/쓰기를 줌. 하위 폴더를 직접 만들었다면 지우고 camserver가 만들게 둠 |
| `go2rtc` 또는 `wireguard` 폴더가 root 소유로 생김 | 없는 경로를 마운트해 Docker가 root로 만듦 | 컨테이너 중지, 그 폴더 삭제, File Station으로 다시 만든 뒤 시작 |
| `no such file or directory` (마운트) | 경로 오타, 볼륨 번호 다름(`volume2` 등) | File Station 속성에서 실제 경로 확인 |
| `address already in use` / `bind: port is already allocated` | DSM이나 다른 패키지가 같은 포트 사용 (443, 80 등) | `CAMSERVER_HTTPS_PORT`를 8443 등 빈 포트로 |
| 화면은 열리는데 영상이 검정 화면 | WebRTC 포트(8555) 막힘, 또는 주소를 잘못 알림 | DSM 방화벽 8555/TCP·UDP 허용, `CAMSERVER_ADMIN_LISTEN`이 실제 NAS 주소인지 확인 |
| ONVIF 검색에 카메라가 안 보임 | host 네트워크가 아님, 카메라 망 연결 안 됨 | compose의 `network_mode: host` 확인, 5단계 LAN 2 설정 확인 |
| 녹화를 지웠는데 공간이 안 늘어남 | 휴지통이나 스냅샷이 붙잡음 | 3-2의 휴지통 끔, 스냅샷 대상에서 제외 |
| 녹화가 갑자기 멈추고 "공간 부족" 알림 | 공유 폴더 할당량이 앱 최대 용량보다 작음 | 할당량을 앱 최대 용량보다 크게 하거나 앱 최대 용량을 줄임 |
| 시간이 9시간 어긋남 | 시간대 미설정 | 두 컨테이너에 `TZ: Asia/Seoul` |
| WireGuard 컨테이너가 바로 멈춤 | `/dev/net/tun` 없음, 권한 부족 | **[초안]** PoC에서 DSM별 해결법 확인 후 보완 |
| 첫 실행 코드를 못 찾음 | 로그가 넘어감 | camserver 컨테이너를 다시 시작하면 소유자 계정이 없는 동안 코드를 다시 출력 **[초안]** |
