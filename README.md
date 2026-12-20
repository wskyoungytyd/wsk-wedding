# 웨딩 일정 서비스 (wsk-wedding)

Go 서버 한 개(`server/`)가 화면(`web/`)과 API(`/api/*`)를 함께 처리하고, Fly.io(싱가포르 `sin`)에서 돌아갑니다.

```
사용자 ──▶ Fly.io wsk-wedding (Go) ──┬─▶ web/ 화면 (로그인, 웨딩 마스터 관리)
                                      ├─▶ /api/* ──▶ Supabase "wsk" Postgres (RLS 적용)
                                      └─▶ 사진·영상 서명 URL ──▶ Fly Tigris (S3)
```

- **DB**: Supabase 프로젝트 `wsk` (ref `hqdfxxcefwyxbdspbrvz`, 싱가포르). 서버가 Postgres에 직접 연결합니다.
  사용자 요청은 트랜잭션마다 `role authenticated` + `request.jwt.claims.sub = account_id` 를 걸어 실행하므로 **DB의 RLS 규칙이 그대로 적용**됩니다.
- **파일**: Fly Tigris 버킷. 큰 파일은 서버를 거치지 않고 브라우저가 서명 URL로 바로 올립니다 (`POST /api/upload-url`).
- **로그인**: `app_accounts` 의 아이디/비밀번호 (테스트 단계: 평문 비교. 운영 전 해시로 바꿀 것).

## 화면 / API
| 경로 | 내용 |
|---|---|
| `/login` | 로그인 |
| `/` | 오른쪽 위 동그라미 = 내 얼굴 사진 등록(사진 선택·카메라). 웨딩 마스터 관리: 목록·검색·등록·수정·삭제, 예식장/홀/시간대 선택 |
| `GET/POST /api/weddings`, `GET/PUT/DELETE /api/weddings/{id}` | 예식 CRUD (권한은 RLS) |
| `GET /api/venues` | 예식장 → 홀 → 시간대 선택 목록 |
| `GET /api/me`, `POST/DELETE /api/me/photo` | 내 정보·얼굴 사진 (Tigris 비공개 저장, DB `app_accounts.photo_key` 에는 키만, 보여줄 때 서명 URL) |
| `POST /api/upload-url` | 사진·영상 업로드용 서명 URL |
| `/healthz`, `/readyz` | 서버 확인 / DB·Tigris 연결 확인 |

## 1. 내 PC에서 해보기 (Go 1.25 이상)
```bash
cd server
DATABASE_URL='postgres://postgres.hqdfxxcefwyxbdspbrvz:비밀번호@aws-1-ap-southeast-1.pooler.supabase.com:5432/postgres?sslmode=require' go run .
# → http://localhost:8080/login
```

## 2. 환경과 브랜치
| 브랜치 | Fly 앱 | 주소 |
|---|---|---|
| `staging` (지금) | `stg-wsk-wedding` | https://stg-wsk-wedding.fly.dev |
| `main` (운영 시작 때 만들 예정) | `wsk-wedding` | https://wsk-wedding.fly.dev |

작업은 `staging` 으로 PR → 머지하면 스테이징에 자동 배포됩니다. 앱마다 Tigris 버킷과 secrets 를 따로 둡니다.

## 3. Fly.io 스테이징 앱 만들기 (처음 한 번)
준비: [flyctl 설치](https://fly.io/docs/flyctl/install/) (`brew install flyctl`) 후 `fly auth login` (금성자동화·종친과 같은 Fly 계정).
아래는 모두 저장소 맨 위 폴더에서 실행합니다. 운영 앱을 만들 때는 `stg-wsk-wedding` 을 `wsk-wedding` 으로 바꿔 같은 순서로 합니다.

```bash
# ① 앱 만들기
fly apps create stg-wsk-wedding

# ② 파일 저장소(Tigris) 만들기 → AWS_* / BUCKET_NAME secrets 가 자동으로 들어감
fly storage create -a stg-wsk-wedding -n stg-wsk-wedding-media

# ③ 비밀값 (저장소에는 절대 넣지 않음)
fly secrets set -a stg-wsk-wedding \
  DATABASE_URL='postgres://postgres.hqdfxxcefwyxbdspbrvz:비밀번호@aws-1-ap-southeast-1.pooler.supabase.com:5432/postgres?sslmode=require' \
  TOKEN_SECRET="$(openssl rand -hex 32)"

# ④ 첫 배포
fly deploy -a stg-wsk-wedding
```
확인: `https://stg-wsk-wedding.fly.dev/readyz` → `{"db":"ok","files":"ok"}`

## 4. 자동 배포 (GitHub Actions)
`staging`·`main` 에 push 하면 `.github/workflows/fly-deploy.yml` 이 해당 앱에 배포합니다 (PR 에서는 빌드 확인만). `FLY_API_TOKEN` 이 없으면 배포는 건너뜁니다. 처음 한 번 토큰 등록:
```bash
fly tokens create org          # 스테이징·운영 앱 모두 배포할 수 있는 토큰. 출력된 값을 복사
```
GitHub 저장소 → Settings → Secrets and variables → Actions → `FLY_API_TOKEN` 으로 저장.

## 알아둘 것
- 로그인 비밀번호는 테스트 단계라 평문 비교입니다. 운영(main) 전에 해시로 바꿔야 합니다.
- 비활성화(`is_active=false`)된 계정은 토큰이 남아 있어도 요청마다 막힙니다.
