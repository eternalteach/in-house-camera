# in-house-camera

가정(먼저)과 회사(이후)의 내부망에서 IP 카메라(RTSP/ONVIF)와 남는 안드로이드 폰을 카메라로 묶어, 정해진 관리자들이 웹과 휴대폰으로 빠르고 안전하게 보는 자체 운영 모니터링 시스템입니다.

- 시놀로지 NAS나 리눅스 서버에 Docker로 설치, 또는 윈도우 PC에 서비스로 설치
- 외부 접속은 WireGuard로만 허용 (공유기 WireGuard 또는 앱 관리 WireGuard 중 선택), 공유기만 있는 환경과 도메인이 없는 가정도 지원
- 실시간 보기(소리 포함), 녹화(용량 기반 자동 삭제), 다시보기, 카메라별 끄기, 웹 푸시 알림, 2단계 인증, 접근 기록
- 관리자는 웹앱(PWA)으로 PC, 안드로이드, 아이폰에서 보기. 카메라용 안드로이드 폰은 APK로 직접 설치하는 카메라 앱 사용 (앱 스토어 불필요)

## 문서

- 설계 문서: [docs/design.md](docs/design.md)
- 설치 안내 (초안)
  - 시놀로지 NAS: [docs/install/synology.md](docs/install/synology.md)
  - 리눅스 서버: [docs/install/linux.md](docs/install/linux.md)
  - 윈도우 PC: [docs/install/windows.md](docs/install/windows.md)

## 시제품 (M0)

첫 시제품은 리눅스 서버에서 먼저 시험하고 시놀로지로 넘어갑니다. **집 안에서만 쓰고 인터넷에 열지 마세요.**

- 계획과 시험 범위: [docs/prototype/plan.md](docs/prototype/plan.md)
- 리눅스에서 켜기: [docs/prototype/linux.md](docs/prototype/linux.md)
- 시놀로지에서 켜기: [docs/prototype/synology.md](docs/prototype/synology.md)
