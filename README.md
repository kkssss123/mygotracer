# MyGoTracer

**한국어** | [日本語](README.ja.md)

[MyGo](https://github.com/kkssss123/mygo) 서버가 남긴 JSONL 로그를 사후 분석하는 단일 바이너리 CLI입니다. 로그를 읽기 좋게 출력하고, 조건별로 필터링하며, 운영 요약 리포트와 종료 코드를 반환합니다. 외부 의존성을 최소화하고 Go 표준 라이브러리 중심으로 구현했습니다.

## 운영 흐름 아키텍처

```text
MyGo Server
    │
    │ JSONL Logs
    ▼
MyGoTracer
    │
    ├── Log Filtering
    ├── Incident Analysis
    └── Usage Summary
             │
             ▼
         Exit Code
             │
             ▼
    External Script / Cron
             │
             ▼
     Discord Webhook
```

MyGo 서버가 남긴 JSONL 로그를 MyGoTracer가 읽어 필터링·분석하고 요약 리포트와 종료 코드를 반환합니다. 알림은 종료 코드를 확인하는 외부 스크립트(cron)가 Discord Webhook으로 보냅니다.

<details>
  <summary>실행 예시 화면</summary>
  <br>

  <img width="1094" height="491" alt="image" src="https://github.com/user-attachments/assets/4d02004a-d8ce-4705-8fc9-2d2a0d0a2c02" />
  <br>
  - 일반 실행 시 출력 예시(CLI)
  <br><br>

  <img width="1030" height="748" alt="image (1)" src="https://github.com/user-attachments/assets/0cd5d33a-4b97-4f9d-82ba-9cb29019c71e" />
  <br>
  - OCI cron을 활용한 Discord Webhook 출력 예시(<code>--summary</code>)

</details>

## 프로젝트 배경

`MyGo`는 요청 로그를 콘솔과 파일에 기록하지만, 저장된 로그를 나중에 보거나 운영 상태를 확인하는 도구는 없었습니다. MyGoTracer는 그 역할만 맡습니다. 실시간 출력은 하지 않고, 저장된 로그를 한 줄씩 읽어 분석합니다. Go의 인터페이스, 오류 처리, 스트리밍 I/O, JSON 역직렬화를 단계적으로 익히려는 목적도 있습니다.

**설계 원칙**

- 무상태 단일 CLI입니다. DB나 상주 프로세스 없이 입력을 읽고 결과를 출력한 뒤 종료합니다.
- 표준 입출력, 로컬 파일, 종료 코드만 사용합니다. 네트워크 통신, webhook 호출은 하지 않습니다.
- 로그를 한 줄씩 처리하므로 대용량 파일도 전체를 메모리에 올리지 않습니다.
- 주기 실행, 중복 실행 방지, 알림 발송은 호출 측(cron, 스크립트)이 맡습니다.
- 방문자는 원본 IP가 아닌 솔트 기반 HMAC-SHA256 해시로만 구분합니다.

## 버전 히스토리

| 버전 | 내용 |
|---|---|
| v0.1 | 스트리밍 파서, 터미널 출력(컬러), 잘못된 행 요약 |
| v0.2 | 레벨·상태 코드·경로·오류·지연 시간 필터 |
| v0.3 | 운영 요약(`--summary`), `--since`, 신규 방문자 감지(`--seen-file`), 종료 코드 `3`·`4` |

## 빠른 시작

Go 1.26 이상이 필요합니다.

```bash
git clone https://github.com/kkssss123/mygotracer.git
cd mygotracer
go build -o mygotracer ./cmd/mygotracer
```

```bash
# 파일 읽기
./mygotracer mygo.log

# 표준 입력
cat mygo.log | ./mygotracer -

# 500 응답 중 느린(500ms 이상) 요청만
./mygotracer --status 500 --slow 500 mygo.log

# 운영 요약
MYGOTRACER_IP_SALT=secret ./mygotracer --summary mygo.log
```

## 사용법

```text
mygotracer [OPTIONS] <INPUT>
```

`<INPUT>`은 로그 파일 하나 또는 `-`(표준 입력)입니다. 옵션은 입력 앞에 두며 각각 한 번만 지정할 수 있습니다.

| 옵션 | 설명 |
|---|---|
| `--level <LEVEL>` | 지정한 레벨 이상만 포함합니다 (`INFO` < `WARN` < `ERROR`, 대소문자 무시). |
| `--status <CODE>` | 상태 코드(100–599)가 정확히 일치하는 HTTP 요청만 포함합니다. |
| `--path <KEYWORD>` | 퍼센트 디코딩된 `path`(쿼리 포함)에 검색어가 들어 있는 로그만 포함합니다. NFC 정규화와 대소문자 무시를 적용합니다. |
| `--errors-only` | `error` 필드가 있는 레코드만 포함합니다. 빈 문자열이어도 포함합니다. |
| `--slow <MS>` | `duration_ms`가 임계값 이상인 HTTP 요청만 포함합니다. |
| `--since <RFC3339>` | 해당 시각 이후(경계 포함)의 레코드만 포함합니다. |
| `--summary` | 로그 행 대신 운영 요약 리포트를 출력합니다. |
| `--seen-file <PATH>` | 신규 정상 세션 상태 파일입니다 (`--summary` 필요). |
| `-h`, `--help` | 사용법을 출력하고 종료합니다. |

필터를 여러 개 지정하면 모두 만족하는 로그만 출력합니다(AND). 일치하는 로그가 없어도 입력에 오류가 없으면 종료 코드는 `0`입니다.

## 입력 로그 형식

한 줄에 JSON 객체 하나인 JSONL이며 MyGo v2.0 로그 스펙을 따릅니다.

- **공통 필드(필수):** `time`(RFC3339), `level`(`INFO`·`WARN`·`ERROR`), `msg`
- **HTTP 요청 로그:** `msg`가 정확히 `"http request"`인 로그입니다. `method`, `path`, `status`(100–599)가 필수이고, `duration_ms`, `remote`, `error`는 선택입니다.
- **시스템 이벤트 로그:** 그 외 모든 로그입니다. `method`나 `path` 같은 필드가 있어도 시스템 이벤트로 분류합니다.
- **알 수 없는 필드**는 무시합니다.
- **잘못된 행**(JSON 문법 오류, 스키마 오류)은 건너뛰고 계속 처리합니다. 종료할 때 stderr에 유형별 건수, 처음 20개의 행 번호, 생략된 개수를 출력하고 종료 코드 `1`을 반환합니다. 빈 행은 무시하며, 빈 입력은 0건으로 성공 처리합니다.

## 운영 요약 (`--summary`)

```bash
mygotracer --summary [FILTER OPTIONS] [--since <RFC3339>] [--seen-file <PATH>] <INPUT>
```

개별 로그 행은 출력하지 않고 사람이 읽을 수 있는 리포트만 stdout에 출력합니다. 입력 품질 지표(전체 행 수, 유효 레코드 수, 오류 행 수)와 서버 세션 상태는 필터와 `--since`에 관계없이 전체 입력 기준입니다.

### 서버 상태와 장애 트리아지

- `Server started` / `Server stopped successfully` 쌍으로 세션 상태를 판정합니다.

  | 상태 | 조건 |
  |---|---|
  | 정상 종료 | start 뒤에 정상 stop이 있음 |
  | 비정상 재시작 | stop 없이 새 start가 나옴 |
  | 실행 중 | EOF까지 stop이 없음 (`running; liveness not guaranteed`) |
  | `unknown` | start 마커가 없거나 로그 회전으로 경계를 알 수 없음 (정보성이며 단독으로 exit `3`을 만들지 않음) |

- 다음을 장애(incident)로 집계합니다.
  - `panic recovered` 이벤트
  - 모든 `5xx` 응답
  - `error` 필드가 있는 `2xx` 응답 (스트리밍·응답 이상)
  - 비정상 재시작을 일으킨 `Server started`
- `2xx + error`의 메시지에 `context canceled`, `broken pipe`, `connection reset by peer`, `connection was aborted`, `forcibly closed by the remote host`가 있으면 클라이언트 취소로 분리합니다. 참고 건수만 표시하고 exit `3`에서는 제외합니다. `5xx`에는 이 예외를 적용하지 않습니다.
- 유형별 전체 건수를 표시하고, 상세는 최신 10건만 시간 내림차순으로 보여 줍니다. 경로는 쿼리를 뺀 pathname이며 오류 메시지는 한 줄, 최대 120자입니다.

### 방문자 퍼널

IP 기반 pseudonymous client key별로 각 단계의 도달 수를 따로 셉니다. 순서는 강제하지 않으며, 실제 방문자 수가 아닌 추정치입니다(NAT, IP 변경, proxy 영향).

| 단계 | 조건 (모두 `error` 필드 없음) |
|---|---|
| 공개 페이지 진입 | `GET /` → 2xx 또는 304 |
| 로그인 성공 | `POST /api/login` → 204 |
| 디렉터리 탐색 | `GET /api/entries`, `q`가 없거나 비어 있음 → 2xx |
| 파일 검색 | `GET /api/entries`, `q`가 비어 있지 않음 → 2xx |
| 파일/미디어 열람 | `GET /api/files` → 2xx 또는 304 |
| ZIP 다운로드 | `POST /api/download-zip` → 2xx |

성공한 ZIP 요청의 `paths`로는 인기 경로 Top 5를 만듭니다.

### 노이즈 분리

- `404` 응답은 서버 장애가 아닌 참고 건수로만 셉니다. 로그만으로 봇 스캐닝과 정상 누락을 구분할 수 없어 scanner로 단정하지 않습니다.
- `POST /api/login`의 `401`은 실패 로그인 시도 건수로만 셉니다.
- `http: TLS handshake error`로 시작하는 이벤트는 `TLS handshake errors` 하나의 카운터로만 셉니다. 주소 등 세부 내용은 출력하지 않습니다.

### 신규 정상 세션 감지

`--seen-file`을 지정하면 처음 보는 클라이언트의 정상 세션을 감지합니다.

- 후보는 성공한 `POST /api/login`(204)과 성공한 보호 API(`/api/entries`, `/api/files`, `/api/download-zip`) 요청입니다.
- 클라이언트는 `remote` 필드의 IP를 정규화한 뒤 `HMAC-SHA256(MYGOTRACER_IP_SALT)`로 해시해 식별합니다. 원본 IP와 해시는 리포트에 출력하지 않습니다. 해석할 수 없는 `remote`는 식별 불가 건수로만 셉니다.
- 상태 파일은 소문자 64자리 hex 해시를 한 줄에 하나씩 저장합니다. 없으면 자동 생성하고, 권한은 `0600`이며 임시 파일에 쓴 뒤 atomic rename으로 교체합니다.
- `--seen-file`이 없으면 퍼널 고유 수만 계산하고 신규 감지와 exit `4`는 비활성화됩니다.

### 환경변수

| 환경변수 | 필수 | 설명 |
|---|---|---|
| `MYGOTRACER_IP_SALT` | `--summary` 시 필수 | IP 해시용 솔트입니다. 없거나 비어 있으면 exit `1`입니다. |
| `MYGOTRACER_OPERATOR_IPS` | 선택 | 쉼표로 구분한 운영자 IP 목록입니다. 같은 방식으로 해시해 비교합니다. 형식이 잘못되면 exit `1`입니다. |

## 종료 코드

| 코드 | 의미 |
|---|---|
| `0` | 정상 |
| `1` | 런타임·I/O·파싱·설정 오류 (잘못된 행 포함) |
| `2` | CLI 사용법·플래그 오류 |
| `3` | 필터 범위 안의 서버 장애 또는 비정상 재시작 |
| `4` | `--seen-file` 사용 시 신규 정상 세션 등록 |

여러 조건이 겹치면 리포트에는 모두 표시하고, 우선순위가 가장 높은 코드 하나만 반환합니다. 우선순위는 `2 > 1 > 3 > 4 > 0`입니다.

## 운영 예시

감시용 서버에서 cron이 로그를 수집하고 `mygotracer --summary`를 실행합니다. 종료 코드에 따라 스크립트가 알림을 보냅니다. `mygotracer`는 webhook URL이나 인증 정보를 받지 않습니다.

| 종료 코드 | 스크립트 동작 |
|---|---|
| `0` | 알림 없음 |
| `1`, `2` | 설정·실행 오류 알림 |
| `3` | 서버 장애 알림 |
| `4` | 신규 정상 세션 알림 |

- `flock`으로 cron 중복 실행을 막습니다.
- 솔트는 고정하고, 3일 주기로 `seen-file`만 삭제해 초기화합니다.
- 프로세스 생존 확인과 재시작은 외부 liveness probe나 systemd가 맡습니다. 로그의 세션 상태만으로는 생존을 보장할 수 없습니다.
- 실제 클라이언트 IP를 `remote`에 정확히 기록하는 일은 MyGo 서버와 proxy 설정의 책임입니다. MyGoTracer는 `X-Forwarded-For`를 다시 해석하지 않습니다.

## 구조

```text
cmd/mygotracer/        진입점, 플래그 처리, 종료 코드
internal/logparse/     JSONL 스트리밍 읽기, 파싱, 필터
internal/summary/      집계, IP 해시, seen-file, 리포트 출력
testdata/              샘플 로그
```

- **표준 라이브러리:** `bufio`(스트리밍 입력), `encoding/json`, `crypto/hmac`, `net/netip`, `flag`, `net/url`, `time`
- **외부 모듈:** `golang.org/x/term`(TTY 감지로 컬러 제어), `golang.org/x/text`(유니코드 정규화와 case-fold)

## 테스트

```bash
go test ./...
go test -race ./...
```

> 개발 과정, OCI 실운영 과정 및 트러블슈팅 기록은 [Notion 개발 기록](https://app.notion.com/p/story2701/MyGoTracer-42d500aa63c8804cb33fd6ed31068a7a?source=copy_link)에 정리하고 있습니다.
