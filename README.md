# Q3

Q3는 대화와 프로젝트 작업을 함께하는 1:1 에이전트다. 에이전트마다 별칭을 붙이고 채팅으로 이름과 호칭을 가르친다. 이름은 직접 수정할 수도 있다. 대화에서 확인한 선호와 작업 경험은 유휴 회고를 거쳐 다음 세션에 반영된다.

## 실행

Go 버전은 [go.mod](go.mod)를 따른다. Node.js 24, pnpm 12, Task가 필요하다. Windows 데스크톱에는 WebView2 런타임이 필요하다.

```powershell
task web:install
task build:all
./bin/q3-desktop.exe
```

[백그라운드 실행](docs/v3/preview.md#백그라운드-실행)이 기본으로 켜져 있어 창을 닫아도 트레이에 남는다. 브라우저로 쓰려면 트레이에서 **Q3 종료**를 선택하고 `./bin/q3.exe serve`를 실행한 뒤 터미널에 출력된 주소를 연다. macOS와 Linux에서는 실행 파일 이름에서 `.exe`를 뺀다.

1. **환경 설정**에서 LLM 공급자와 기본 대화 모델을 선택한다. 회고 모델과 Decisions 모델도 에이전트별로 지정할 수 있다.
2. 에이전트를 만들고 일반 대화로 시작하거나 프로젝트 폴더를 연결한다.
3. **도구**에서 MCP 서버와 Loom 저장 한도를 설정한다. 아카이브·지식·스킬 검색은 **임베딩과 검색**에서 Qdrant 또는 OpenSearch에 연결한다.

기본 데이터 폴더는 `~/.q3`다. `Q3_DATA_DIR`로 바꿀 수 있다. 같은 데이터 폴더는 한 번에 한 프로세스만 사용한다.

Windows에서 NSIS를 설치하고 `task package:windows`를 실행하면 `bin/Q3-Setup.exe`와 `bin/Q3-portable.zip`이 생성된다. [설치와 배포](docs/v3/preview.md#설치와-배포) 및 [사용량과 복구](docs/v3/preview.md#사용량과-복구)에서 세부 동작을 확인할 수 있다.

## 개발

- `task build:q3`로 웹 UI를 포함한 CLI와 브라우저 서버를 빌드한다.
- `task build:q3-desktop`으로 Wails 3 데스크톱 앱을 빌드한다.
- `task test:all`로 프런트엔드 검사와 두 Go 모듈의 테스트를 실행한다.

[사용법과 설정](docs/v3/preview.md) · [설계와 구현 범위](docs/v3/blueprint.md) · [Q1·Q2 계승 현황과 실사용 검증](docs/v3/inheritance.md) · [검색 서버 실행 예시](compose.q3.yaml)
