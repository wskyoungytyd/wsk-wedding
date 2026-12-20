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
| `/` | 웨딩 마스터 관리: 목록·검색·등록·수정·삭제, 예식장/홀/시간대 선택 |
| `GET/POST /api/weddings`, `GET/PUT/DELETE /api/weddings/{id}` | 예식 CRUD (권한은 RLS) |
| `GET /api/venues` | 예식장 → 홀 → 시간대 선택 목록 |
| `POST /api/upload-url` | 사진·영상 업로드용 서명 URL |
| `/healthz`, `/readyz` | 서버 확인 / DB·Tigris 연결 확인 |

## 1. 내 PC에서 해보기 (Go 1.25 이상)
```bash
cd server
DATABASE_URL='postgres://postgres.hqdfxxcefwyxbdspbrvz:비밀번호@aws-1-ap-southeast-1.pooler.supabase.com:5432/postgres?sslmode=require' go run .
# → http://localhost:8080/login
```

## 2. Fly.io 배포 (처음 한 번)
준비: [flyctl 설치](https://fly.io/docs/flyctl/install/) (`brew install flyctl`) 후 `fly auth login` (금성자동화·종친과 같은 Fly 계정).
아래는 모두 저장소 맨 위 폴더에서 실행합니다.

```bash
# ① 앱 만들기 (fly.toml 그대로 사용)
fly apps create wsk-wedding

# ② 파일 저장소(Tigris) 만들기 → AWS_* / BUCKET_NAME secrets 가 자동으로 들어감
fly storage create -a wsk-wedding -n wsk-wedding-media

# ③ 비밀값 (저장소에는 절대 넣지 않음)
fly secrets set -a wsk-wedding \
  DATABASE_URL='postgres://postgres.hqdfxxcefwyxbdspbrvz:비밀번호@aws-1-ap-southeast-1.pooler.supabase.com:5432/postgres?sslmode=require' \
  TOKEN_SECRET="$(openssl rand -hex 32)"

# ④ 첫 배포
fly deploy
```
확인: `https://wsk-wedding.fly.dev/readyz` → `{"db":"ok","files":"ok"}`

## 3. 자동 배포 (GitHub Actions)
`main` 에 push 하면 `.github/workflows/fly-deploy.yml` 이 배포합니다 (PR 에서는 빌드 확인만). `FLY_API_TOKEN` 이 없으면 배포는 건너뜁니다. 처음 한 번 토큰 등록:
```bash
fly tokens create deploy -a wsk-wedding     # 출력된 값을 복사
```
GitHub 저장소 → Settings → Secrets and variables → Actions → `FLY_API_TOKEN` 으로 저장.
