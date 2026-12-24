# 시제품을 시놀로지에서 켜기

> **아직 시놀로지에서 시험하지 않았습니다.** [리눅스 서버](linux.md)에서 먼저 확인한 다음 진행합니다. **[확인 필요]** 는 실제 NAS에서만 알 수 있는 부분입니다.

인터넷에 열지 마세요. 다른 점만 적습니다. 인증서 설치, 첫 접속, 카메라 연결, 확인할 것은 [리눅스 안내](linux.md)의 7~10단계와 같습니다.

## 필요한 것

- DSM 7.2 이상, **Container Manager**를 설치할 수 있는 모델 **[확인 필요: 모델명]**
- 모델의 CPU 종류. DSM **제어판 > 정보 센터**에서 CPU를 보고, 인텔이나 AMD면 `server-amd64`, Realtek 등 ARM 64비트면 `server-arm64`를 받습니다.
- NAS 주소 고정

## 폴더

| NAS의 폴더 | 컨테이너 안 | 내용 |
|---|---|---|
| `/volume1/camera-data` (공유 폴더) | camserver `/data` | 계정, 카메라 목록, 키, `public/ca.crt` |
| (메모리) | camserver와 go2rtc `/ipc` | 두 컨테이너 사이의 비밀번호 **[확인 필요: DSM에서 메모리 볼륨이 되는지]** |
| `/volume1/docker/in-house-camera` | 붙이지 않음 | `compose.yaml`, `.env` |

볼륨이 `volume1`이 아니면 그 부분만 바꿉니다. File Station에서 공유 폴더를 오른쪽 클릭 > 속성으로 실제 경로를 볼 수 있습니다.

## 순서

1. **전용 사용자와 공유 폴더:** [설치 안내](../install/synology.md)의 2단계(`camsvc` 사용자), 3-1단계(`camera-data` 공유 폴더), 4단계(UID와 GID 확인)를 그대로 합니다. 녹화 폴더와 `tls.conf` 파일은 만들지 않습니다.
2. **이미지 넣기:** Container Manager > **이미지 > 작업 > 가져오기 > 파일에서 추가**로 `in-house-camera-amd64.tar.gz`(또는 `arm64`)를 고릅니다. 목록에 `in-house-camera:prototype`이 나오면 됩니다. **[확인 필요: 압축된 파일을 받지 않으면 압축을 풀어 `.tar`로 넣기]**
3. **설정 파일:** `docker` 공유 폴더에 `in-house-camera` 폴더를 만들고 `compose.yaml`과 `.env`(`.env.example`의 이름을 바꾼 것)를 올립니다. `.env`에서 다음을 바꿉니다.

   ```
   PUID=1027                            ← camsvc의 UID
   PGID=100                             ← camsvc의 GID
   DATA_DIR=/volume1/camera-data
   ADMIN_LISTEN=192.168.0.10            ← NAS 주소
   CAMERA_SUBNETS=192.168.0.0/24
   ```

   다른 패키지가 8443이나 8555를 쓰면 `HTTPS_PORT`, `MEDIA_PORT`를 바꿉니다.
4. **켜기:** Container Manager > **프로젝트 > 생성**에서 이름 `in-house-camera`, 경로 `/docker/in-house-camera`를 고르고 있는 `compose.yaml`을 씁니다. **[확인 필요: Container Manager가 `.env`를 읽는지. 읽지 않으면 `compose.yaml`의 `${...}` 자리에 값을 직접 적음]**
5. **로그 확인:** 프로젝트 > `in-house-camera` > `camserver` 컨테이너의 로그에서 `setup_code`와 접속 주소를 봅니다.
6. **DSM 방화벽을 켜 두었다면:** 집 안 망에서 오는 8443/TCP와 8555/UDP만 허용합니다. 1984와 8554는 열지 않습니다.
7. **인증서 파일:** File Station에서 `camera-data/public/ca.crt`를 내려받아 보는 기기에 설치합니다. 그다음 [리눅스 안내 8단계](linux.md#8-첫-접속)로 갑니다. 다 끝나면 관리자 계정에 준 `camera-data` 권한을 거둡니다.

## 시놀로지에서 확인할 것

- 컨테이너 보호 옵션(읽기 전용, 권한 버리기)과 메모리 볼륨이 DSM의 Docker에서 그대로 되는지
- `camsvc` 권한으로 공유 폴더에 쓸 수 있는지. 안 되면 로그에 `cannot write to the data folder`가 나옵니다.
- go2rtc 컨테이너가 IP 카메라에 닿는지. DSM 방화벽이나 [설치 안내](../install/synology.md) 5단계의 전달 차단 규칙이 이 길을 막을 수 있습니다.
- 첫 화면까지 걸리는 시간, 지연, CPU와 메모리

## 지우기

Container Manager에서 프로젝트를 중지하고 삭제한 뒤 이미지 `in-house-camera:prototype`을 지웁니다. 공유 폴더 `camera-data`에는 이 시제품의 데이터만 있는지 확인하고 지웁니다. `camsvc` 사용자, 방화벽 규칙, 보는 기기의 인증서도 지웁니다.
