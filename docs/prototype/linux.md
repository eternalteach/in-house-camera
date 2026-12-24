# 시제품을 리눅스 서버에서 켜기

M0 시제품용 안내입니다. 완성판 설치 안내는 [docs/install/linux.md](../install/linux.md)입니다.

`$`로 시작하는 줄은 서버의 터미널에 넣는 명령입니다. `$`는 빼고 넣습니다. 예시 주소 `192.168.0.20`(서버)과 `192.168.0.0/24`(집 안 망)는 내 값으로 바꿉니다.

## 먼저 알아 둘 것

- **인터넷에 열지 마세요.** 공유기에서 포트 포워딩을 하지 않습니다. 시제품에는 완성판의 보안 기능이 다 들어 있지 않습니다([빠진 보안 기능](#아직-없는-보안-기능)).
- **다른 일도 하는 서버라면:** 그 서버의 관리자(root)와 `docker` 그룹에 든 계정은 카메라 영상과 비밀 키에 모두 닿을 수 있습니다. 자동 빌드나 자동 테스트를 돌리는 계정도 마찬가지입니다. 1단계에서 확인합니다.
- 새로 깔 프로그램은 Docker뿐이고, 이미 있으면 없습니다.

---

## 1. 서버 상태 확인 (바꾸는 것 없음)

이 단계의 명령은 보기만 합니다. 결과를 보고 진행할지 정합니다.

```sh
$ uname -m                          # x86_64 또는 aarch64
$ docker version --format '{{.Server.Version}}'
$ docker compose version
$ df -h ~                           # 1GB 이상 비어 있으면 충분
$ hostname -I                       # 서버의 집 안 망 주소
$ ss -lntu | grep -E ':(8443|8555|1984|8554)\b'
$ docker ps --format 'table {{.Names}}\t{{.Ports}}'
$ free -h                           # "available"이 1GB 이상
$ getent group docker               # 영상에 닿을 수 있는 계정들
$ docker ps -q | xargs -r docker inspect -f '{{.Name}} {{range .Mounts}}{{.Source}} {{end}}' | grep docker.sock
$ sudo ufw status                   # "command not found"나 "inactive"면 6단계를 건너뜀
```

| 결과 | 할 일 |
|---|---|
| Docker 24 이상, Compose 2.20 이상 | 그대로 진행 |
| Docker가 없음 | Docker 공식 문서의 "Install Docker Engine"대로 설치. 이미 Docker가 돌고 있는 서버라면 버전만 올리는 것도 다른 컨테이너를 다시 시작시키므로 먼저 일정을 확인 |
| `ss` 결과에 줄이 나옴 | 그 포트는 다른 프로그램이 쓰는 중. **그 프로그램은 건드리지 말고** 4단계에서 우리 쪽 포트를 바꿈 |
| `docker` 그룹에 모르는 계정이나 자동 작업 계정이 있음 | 그 계정이 영상을 봐도 괜찮은지 먼저 결정 |
| `docker.sock` 줄에 컨테이너가 나옴 (자동 빌드 러너에 흔함) | 그 컨테이너에서 도는 작업은 이 서버의 모든 것에 닿을 수 있음. 누가 그 작업을 실행할 수 있는지 확인하고 괜찮은지 결정 |
| 서버가 카메라, 폰과 다른 망에 있음 | 이 시제품으로는 볼 수 없음. 같은 집 안 망에 있는 기기에 설치 |

## 2. 파일 옮기기

1. PC에서 저장소의 [Actions](https://github.com/eternalteach/in-house-camera/actions/workflows/prototype.yml) 화면을 열고, 맨 위의 성공한 실행을 누릅니다. GitHub에 로그인해야 내려받을 수 있습니다.
2. 아래쪽 **Artifacts**에서 받습니다.
   - `uname -m`이 `x86_64`면 **server-amd64**, `aarch64`면 **server-arm64**
   - 안드로이드 폰도 쓸 거면 **android-camera-app**
3. 압축을 풀어 서버로 복사합니다. PC의 터미널에서:

```sh
$ scp in-house-camera-amd64.tar.gz compose.yaml .env.example SHA256SUMS 내계정@192.168.0.20:~/
```

4. 서버에서 파일이 온전한지 확인하고 이미지를 넣습니다.

```sh
$ sha256sum -c SHA256SUMS
$ docker load -i in-house-camera-amd64.tar.gz
```

`docker` 명령에서 권한 오류가 나면 앞에 `sudo`를 붙입니다.

> 내려받는 대신 서버에서 직접 만들 수도 있습니다. 저장소를 받은 폴더에서 `docker build -f server/Dockerfile -t in-house-camera:prototype .`

## 3. 폴더 만들기

시험용이므로 내 계정의 홈 폴더 하나에 모두 둡니다. 관리자 권한이 필요 없고, 지울 때도 이 폴더만 지우면 됩니다.

```sh
$ mkdir -p ~/in-house-camera/data
$ chmod 750 ~/in-house-camera/data
$ mv ~/compose.yaml ~/in-house-camera/
$ mv ~/.env.example ~/in-house-camera/.env
```

| 서버의 폴더 | 컨테이너 안 | 내용 | 잃어버리면 |
|---|---|---|---|
| `~/in-house-camera/data/db` | `/data/db` | 계정, 카메라 목록 | 처음부터 다시 설정 |
| `~/in-house-camera/data/secrets` | `/data/secrets` | 암호화 키, 인증서 키 | 카메라를 다시 등록하고, 보는 기기에 인증서를 다시 설치 |
| `~/in-house-camera/data/public` | `/data/public` | 보는 기기에 설치할 `ca.crt` | 위와 같음 |
| (메모리) | `/ipc` | 두 컨테이너 사이의 비밀번호 | 켤 때마다 새로 만듦 |
| `~/in-house-camera` | 붙이지 않음 | `compose.yaml`, `.env` | 다시 복사 |

데이터 폴더는 **서버 자체 디스크**에 둡니다. NAS를 붙인 폴더(SMB, NFS)에 두면 DB가 깨질 수 있습니다. 이 시제품은 녹화하지 않으므로 녹화 폴더는 없습니다.

> 오래 쓸 서버라면 로그인할 수 없는 전용 계정(`camsvc`)과 `/srv/in-house-camera`를 씁니다. 만드는 법은 [완성판 안내](../install/linux.md) 2~3단계와 같고, 아래에서 경로와 `PUID`, `PGID`만 바꿉니다.

## 4. 설정 넣기

```sh
$ id -u; id -g                      # PUID와 PGID에 넣을 숫자
$ echo ~/in-house-camera/data       # DATA_DIR에 넣을 경로
$ nano ~/in-house-camera/.env
```

| 이름 | 넣을 값 |
|---|---|
| `PUID`, `PGID` | 위 명령의 첫 번째, 두 번째 숫자. `0`(root)은 쓰지 않음 |
| `DATA_DIR` | 위 명령에 나온 경로 그대로. `~`는 쓸 수 없음 |
| `ADMIN_LISTEN` | 서버의 집 안 망 주소. `0.0.0.0`은 받지 않음 |
| `CAMERA_SUBNETS` | IP 카메라가 있는 대역. 이 대역 밖의 주소는 카메라로 등록할 수 없음 |
| `HTTPS_PORT`, `MEDIA_PORT`, `GO2RTC_API_PORT`, `GO2RTC_RTSP_PORT` | 1단계에서 겹친 포트만 다른 번호로 (예: 18443, 18555, 11984, 18554) |

서버 주소가 바뀌면 인증서를 새로 만들게 되므로, 공유기에서 이 서버의 주소를 고정해 둡니다.

## 5. 켜기

```sh
$ cd ~/in-house-camera
$ docker compose up -d
$ docker compose logs camserver
```

로그에 이런 줄이 나오면 켜진 것입니다.

```
... setup_code=ABCD...                          ← 8단계에서 쓰는 일회용 코드
... file=/data/public/ca.crt ca_sha256=41:64...
... open=https://192.168.0.20:8443              ← 접속할 주소
```

이 명령은 우리 컨테이너 두 개(`in-house-camera-...`)만 만들고, 다른 컨테이너는 건드리지 않습니다. 서버를 다시 켜면 저절로 켜집니다.

## 6. 방화벽 (ufw가 켜져 있을 때만)

지금 있는 규칙은 그대로 두고, 집 안 망에서 오는 두 포트만 더합니다. 포트를 바꿨으면 그 번호로 넣습니다.

```sh
$ sudo ufw allow from 192.168.0.0/24 to any port 8443 proto tcp comment in-house-camera
$ sudo ufw allow from 192.168.0.0/24 to any port 8555 proto udp comment in-house-camera
```

1984와 8554는 열지 않습니다.

## 7. 보는 기기에 인증서 설치

집 안 서버라 정식 인증서가 없습니다. 대신 서버가 만든 인증서를 보는 기기에 한 번 설치합니다. 이 인증서는 **이 서버의 주소만** 보증하도록 제한되어 있습니다.

1. 파일을 **서버에서 직접** 복사합니다. 웹이나 메신저로 받지 않습니다.

```sh
$ scp 내계정@192.168.0.20:in-house-camera/data/public/ca.crt in-house-camera-ca.crt     # PC에서
```

2. 기기에 설치합니다.

| 기기 | 방법 |
|---|---|
| 윈도우 | 파일 더블클릭 > **인증서 설치** > 현재 사용자 > **모든 인증서를 다음 저장소에 저장** > **신뢰할 수 있는 루트 인증 기관**. 브라우저를 껐다 켬 |
| 맥 | 파일 더블클릭 > 키체인에 추가 > 그 인증서를 열어 신뢰 > **항상 신뢰** |
| 안드로이드 | 파일을 폰으로 옮긴 뒤 설정에서 "CA 인증서"를 검색해 설치 (화면 잠금이 있어야 함) |
| 아이폰 | 파일을 AirDrop 등으로 옮겨 프로파일 설치 > 설정 > 일반 > 정보 > **인증서 신뢰 설정**에서 켬 |

크롬, 엣지, 사파리를 권합니다. 파이어폭스는 인증서를 따로 관리해 설정에서 한 번 더 넣어야 할 수 있습니다.

## 8. 첫 접속

1. 브라우저에서 로그에 나온 주소(예: `https://192.168.0.20:8443`)를 엽니다. **인증서 경고가 뜨면 멈추고** 7단계를 다시 합니다. 경고를 넘기고 비밀번호를 넣지 마세요.
2. 로그의 설치 코드를 넣고 아이디와 비밀번호(12자 이상)를 정합니다.
3. 인증 앱(Google Authenticator 등)으로 QR 코드를 찍고 6자리 숫자를 넣습니다.

## 9. 카메라 연결

**IP 카메라:** **카메라 추가**를 누르고 RTSP 주소를 넣습니다. 형식은 보통 `rtsp://아이디:비밀번호@카메라주소:554/경로`이고, 경로는 제조사마다 다릅니다. 비밀번호에 `#`이 있으면 `%23`으로, `@`가 있으면 `%40`으로 바꿔 적습니다.

**안드로이드 폰 (Android 10 이상):**

1. `in-house-camera.apk`를 폰으로 옮겨 설치합니다. "출처를 알 수 없는 앱" 허용은 설치한 뒤 다시 끕니다.
2. 폰을 서버와 같은 집 안 Wi-Fi에 연결하고 앱을 열어 카메라와 마이크를 허용합니다. 소리가 필요 없으면 마이크는 거부해도 됩니다.
3. 웹 화면에서 **폰 연결**을 누르고, 나온 QR 코드를 앱으로 비춥니다. 폰에는 인증서를 설치하지 않아도 됩니다.
4. 앱에서 **앱이 화면을 끄도록 허용**과 **배터리 절전에서 빼기**를 한 번씩 누릅니다. 삼성 폰은 설정 > 배터리에서 이 앱을 "절전 예외"에도 넣습니다.

연결되면 화면이 15초 보인 뒤 꺼지고 촬영은 계속됩니다. 화면을 켜거나 누르면 다시 15초 보입니다. 폰을 다시 켠 뒤에는 앱을 직접 열어야 합니다.

> **주의:** 화면 잠금이 없는 폰은 집어 든 사람이 설정에서 Wi-Fi 비밀번호를 볼 수 있습니다. 시제품에는 카메라 앱만 열리게 잠그는 기능이 아직 없으니, 남의 손이 닿지 않는 곳에 둡니다.

## 10. 이 서버에서 확인할 것

개발 환경에서는 가짜 카메라로만 시험했습니다. 아래는 실제 장비에서만 알 수 있습니다.

| 확인 | 방법 | 기대 |
|---|---|---|
| 다른 프로그램에 영향이 없나 | 켜기 전과 뒤에 `docker ps` 비교 | 원래 있던 컨테이너가 그대로 |
| 밖으로 열린 포트 | `ss -lntu \| grep -E ':(1984\|8554)'` | 1984와 8554는 `127.0.0.1`에만 |
| 첫 화면까지 걸리는 시간 | 카메라를 크게 보면 아래에 "첫 화면 0.0초" 표시 | 1초 이하 |
| 지연 | 폰 시계 초침을 카메라로 비추고, 시계와 화면을 한 사진에 찍어 비교 | 0.5초 이하 |
| 여러 기기 | PC와 폰에서 동시에 보기 | 둘 다 끊기지 않음 |
| 로그인 끊기 | 한 기기에서 보는 동안 다른 기기의 **로그인한 기기**에서 끊기 | 5초 안에 멈춤 |
| 카메라 전원 껐다 켜기 | 1분 뒤 다시 켬 | 저절로 다시 나옴 |
| 서버 부담 | `docker stats --no-stream` | CPU와 메모리 기록 |
| 폰 24시간 촬영 | 화면이 꺼진 채 하루 두기 | 끊김, 온도, 배터리 기록 |

## 끄기, 새 버전, 지우기

```sh
$ cd ~/in-house-camera
$ docker compose stop                    # 잠깐 끄기 (켜기: start)
```

**새 버전:** 새 이미지를 2단계처럼 `docker load`로 넣고 `docker compose up -d`를 다시 실행합니다. 데이터는 그대로입니다.

**비밀번호나 인증 앱을 잃어버렸을 때:** 카메라 목록은 남기고 계정만 지웁니다. 새 설치 코드가 로그에 나옵니다.

```sh
$ docker compose exec camserver /usr/local/bin/camserver reset-login
```

**깨끗이 지우기:** 이 시제품이 만든 것만 지웁니다. `docker system prune`처럼 전체를 정리하는 명령은 다른 프로젝트의 것까지 지우므로 쓰지 않습니다.

```sh
$ cd ~/in-house-camera
$ docker compose down -v                 # 컨테이너 두 개와 전용 네트워크
$ docker image rm in-house-camera:prototype
$ docker ps -a --filter ancestor=alexxit/go2rtc:1.11.0    # 다른 곳에서 쓰지 않으면 이 이미지도 지움
$ cd ~ && ls -A in-house-camera               # 지울 내용 확인: .env, compose.yaml, data
$ rm -r ~/in-house-camera                     # 계정과 카메라 목록까지 영구 삭제
$ sudo ufw status numbered                    # 6단계를 했을 때만: in-house-camera라고 적힌 규칙을 번호로 지움
```

보는 기기에 설치한 인증서("in-house-camera ...")와 폰의 앱도 지웁니다. 앱이 지워지지 않으면 폰 설정의 "기기 관리자 앱"에서 먼저 끕니다.

## 문제가 있을 때

| 증상 | 확인 |
|---|---|
| `port 8443/TCP is used by another program` | `.env`의 `HTTPS_PORT`를 바꾸고 `docker compose up -d` |
| go2rtc가 `port is already allocated`로 안 켜짐 | `GO2RTC_API_PORT`나 `GO2RTC_RTSP_PORT`를 바꿈 |
| `cannot write to the data folder` | 데이터 폴더의 주인과 `.env`의 `PUID`, `PGID`가 같은지 확인 |
| `this server does not have the address` | `ADMIN_LISTEN`이 `hostname -I`에 나온 주소인지 확인 |
| `wrong_host`가 나옴 | 로그에 나온 주소 그대로 접속. 이름이나 다른 주소로는 열리지 않음 |
| 화면은 열리는데 영상이 "연결하고 있어요"에서 멈춤 | 8555/UDP가 방화벽에서 막혔는지 확인 |
| `could not find an available, non-overlapping IPv4 address pool` | Docker 네트워크가 너무 많음. 다른 프로젝트의 네트워크를 지우지 말고, 서버 관리자와 상의 |
| 카메라가 "끊김" | 주소, 비밀번호, 경로 확인. 자세한 이유는 `docker compose logs go2rtc` |
| 폰 앱이 "서버에 닿지 않아요" | 폰이 같은 Wi-Fi인지, 게스트 Wi-Fi가 아닌지 확인 |

## 아직 없는 보안 기능

완성판 설계에는 있지만 시제품에는 없는 것입니다.

- 카메라 전용 망 분리. IP 카메라의 영상(RTSP)은 암호화되지 않은 채 집 안 망을 지납니다.
- 폰 전용 모드와 재부팅 후 자동 시작
- 민감한 작업 때 2단계 인증 다시 확인, 새 로그인 알림, 복구 코드, 패스키, 접근 기록 화면(기록은 컨테이너 로그에만 남음)
- 정식 인증서(DuckDNS), 백업, 자동 업데이트
- 집 밖에서 안전하게 보기(WireGuard)
