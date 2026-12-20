package main

// 신랑·신부
//   POST /api/signup                 가입 {loginId, password, name, phone, coupleRole: groom|bride} → 바로 로그인 토큰
//   GET  /api/my/wedding             내 예식 + 장면 목록 (파일 URL 포함). 아직 없으면 wedding=null
//   POST /api/my/wedding             직접 예식장·홀·시간대·날짜 고르기 → 예식 생성 + 기본 장면 복사
//   PUT  /api/my/scenes/{id}         장면 메모·곡 등 수정
// 예식장 관리자
//   GET  /api/couples/unassigned     아직 예식이 없는 신랑·신부
//   POST /api/couples/assign         {hallId, timeSlotId, weddingDate, groomId, brideId, title} → 예식 생성 + 장면 복사

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// 개발자 도구: 스테이징 앱(stg-*)이거나 DEV_TOOLS=1 일 때만
func devTools() bool {
	return strings.HasPrefix(env("FLY_APP_NAME"), "stg-") || env("DEV_TOOLS") == "1"
}

var loginIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{4,30}$`)

// 가입 남용 막기: IP당 1분에 5번
var signupHits = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func tooMany(ip string) bool {
	signupHits.Lock()
	defer signupHits.Unlock()
	now := time.Now()
	var keep []time.Time
	for _, t := range signupHits.m[ip] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	keep = append(keep, now)
	signupHits.m[ip] = keep
	return len(keep) > 5
}

func clientIP(r *http.Request) string {
	if v := r.Header.Get("Fly-Client-IP"); v != "" {
		return v
	}
	return r.RemoteAddr
}

func (a *API) signup(w http.ResponseWriter, r *http.Request) {
	if tooMany(clientIP(r)) {
		fail(w, 429, "잠시 후 다시 시도하세요")
		return
	}
	var in struct{ LoginID, Password, Name, Phone, CoupleRole string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		fail(w, 400, "잘못된 요청")
		return
	}
	in.LoginID, in.Name, in.Phone = strings.TrimSpace(in.LoginID), strings.TrimSpace(in.Name), strings.TrimSpace(in.Phone)
	switch {
	case !loginIDRe.MatchString(in.LoginID):
		fail(w, 400, "아이디는 영문·숫자 4~30자로 입력하세요")
		return
	case len(in.Password) < 4:
		fail(w, 400, "비밀번호는 4자 이상 입력하세요")
		return
	case in.Name == "":
		fail(w, 400, "이름을 입력하세요")
		return
	case in.CoupleRole != "groom" && in.CoupleRole != "bride":
		fail(w, 400, "신랑/신부를 선택하세요")
		return
	}
	var acc Account
	err := a.db.pool.QueryRow(r.Context(), `
		insert into app_accounts (login_id, password, account_type, name, phone, couple_role, last_login_at)
		values ($1, $2, 'couple', $3, $4, $5, now()) returning account_id::text, account_type, name`,
		in.LoginID, in.Password, in.Name, nz(in.Phone), in.CoupleRole).Scan(&acc.ID, &acc.Type, &acc.Name)
	if err != nil {
		if strings.Contains(err.Error(), "23505") {
			fail(w, 409, "이미 쓰고 있는 아이디입니다")
			return
		}
		dbError(w, "가입", err)
		return
	}
	writeJSON(w, 201, map[string]any{"token": a.sign(acc), "account": acc})
}

type MyScene struct {
	ID          string   `json:"weddingSceneId"`
	Seq         int      `json:"seq"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	StartOffset *int     `json:"startOffsetMin"`
	Duration    *int     `json:"durationMin"`
	MusicTitle  string   `json:"musicTitle"`
	MusicArtist string   `json:"musicArtist"`
	Memo        string   `json:"memo"`
	MediaType   string   `json:"mediaType"`
	MaxSeconds  *int     `json:"maxMediaSeconds"`
	IsOptional  bool     `json:"isOptional"`
	IsSkipped   bool     `json:"isSkipped"`
	MediaKey    string   `json:"mediaKey"`
	MediaMime   string   `json:"mediaMime"`
	MediaBytes  *int64   `json:"mediaBytes"`
	MediaSec    *float64 `json:"mediaSeconds"`
	MediaURL    string   `json:"mediaUrl"`
	DownloadURL string   `json:"downloadUrl,omitempty"` // 개발자 도구용 (스테이징)
	SampleKey   string   `json:"-"`
	SampleURL   string   `json:"sampleUrl"`
}

func (a *API) myWedding(ctx context.Context, acc string) (*Wedding, []MyScene, string, error) {
	var w *Wedding
	scenes := []MyScene{}
	role := ""
	err := a.db.asUser(ctx, acc, func(tx pgx.Tx) error {
		var wid string
		err := tx.QueryRow(ctx, `select m.wedding_id::text, m.role from wedding_members m join weddings w using (wedding_id)
			where m.account_id = auth.uid() and w.status <> '취소' order by w.wedding_date desc nulls last limit 1`).Scan(&wid, &role)
		if err == pgx.ErrNoRows {
			return nil
		} else if err != nil {
			return err
		}
		x, err := scanWedding(tx.QueryRow(ctx, "select "+weddingCols+" where w.wedding_id = $1", wid))
		if err != nil {
			return err
		}
		w = &x
		rows, err := tx.Query(ctx, `
			select ws.wedding_scene_id::text, ws.seq, ws.name, coalesce(ws.description,''), ws.start_offset_min, ws.duration_min,
			       coalesce(ws.music_title,''), coalesce(ws.music_artist,''), coalesce(ws.memo,''), ws.media_type, hs.max_media_seconds,
			       coalesce(hs.is_optional,false), ws.is_skipped, coalesce(ws.media_key,''), coalesce(ws.media_mime,''), ws.media_bytes,
			       ws.media_seconds::float8, coalesce(hs.sample_media_key,'')
			  from wedding_scenes ws left join hall_scenes hs on hs.hall_scene_id = ws.hall_scene_id
			 where ws.wedding_id = $1 order by ws.seq`, wid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s MyScene
			if err := rows.Scan(&s.ID, &s.Seq, &s.Name, &s.Description, &s.StartOffset, &s.Duration, &s.MusicTitle, &s.MusicArtist,
				&s.Memo, &s.MediaType, &s.MaxSeconds, &s.IsOptional, &s.IsSkipped, &s.MediaKey, &s.MediaMime, &s.MediaBytes,
				&s.MediaSec, &s.SampleKey); err != nil {
				return err
			}
			scenes = append(scenes, s)
		}
		return rows.Err()
	})
	if err == nil && a.files != nil {
		for i := range scenes {
			if scenes[i].MediaKey != "" {
				scenes[i].MediaURL, _ = a.files.downloadURL(ctx, scenes[i].MediaKey)
				if devTools() {
					scenes[i].DownloadURL, _ = a.files.attachmentURL(ctx, scenes[i].MediaKey)
				}
			}
			if scenes[i].SampleKey != "" {
				scenes[i].SampleURL, _ = a.files.downloadURL(ctx, scenes[i].SampleKey)
			}
		}
	}
	return w, scenes, role, err
}

func (a *API) my(w http.ResponseWriter, r *http.Request, acc Account) {
	ctx := r.Context()
	switch {
	case r.URL.Path == "/api/my/wedding" && r.Method == "GET":
		wd, scenes, role, err := a.myWedding(ctx, acc.ID)
		if err != nil {
			dbError(w, "내 예식 조회", err)
			return
		}
		out := map[string]any{"wedding": wd, "scenes": scenes, "role": role}
		if devTools() && a.files != nil { // 스테이징에서만: 버킷·주소 만료 정보
			out["dev"] = map[string]any{"bucket": a.files.bucket, "endpoint": env("AWS_ENDPOINT_URL_S3"),
				"expiresAt": time.Now().Add(urlTTL).Format(time.RFC3339), "ttlMinutes": int(urlTTL.Minutes())}
		}
		writeJSON(w, 200, out)

	case r.URL.Path == "/api/my/wedding" && r.Method == "POST":
		var in struct{ HallID, TimeSlotID, WeddingDate string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.HallID == "" || in.WeddingDate == "" {
			fail(w, 400, "홀과 예식일을 고르세요")
			return
		}
		var id string
		err := a.db.asUser(ctx, acc.ID, func(tx pgx.Tx) error {
			var role, name string
			if err := tx.QueryRow(ctx, `select coalesce(couple_role,''), name from app_accounts where account_id = auth.uid()`).Scan(&role, &name); err != nil {
				return err
			}
			var exists bool
			tx.QueryRow(ctx, `select exists(select 1 from wedding_members m join weddings w using (wedding_id)
				where m.account_id = auth.uid() and w.status <> '취소')`).Scan(&exists)
			if exists {
				return errUser("이미 예식이 있습니다")
			}
			groom, bride := any(nil), any(nil)
			if role == "groom" {
				groom = name
			} else if role == "bride" {
				bride = name
			}
			if err := tx.QueryRow(ctx, `insert into weddings (hall_id, time_slot_id, wedding_date, groom_name, bride_name, status, created_by)
				values ($1::uuid, $2::uuid, $3::date, $4, $5, '준비중', auth.uid()) returning wedding_id::text`,
				in.HallID, nz(in.TimeSlotID), in.WeddingDate, groom, bride).Scan(&id); err != nil {
				return err
			}
			if role != "" { // owner 와 함께 신랑/신부 역할도
				if _, err := tx.Exec(ctx, `insert into wedding_members (wedding_id, account_id, role) values ($1, auth.uid(), $2)
					on conflict (wedding_id, account_id) do nothing`, id, role); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, "select copy_hall_scenes_to_wedding($1)", id)
			return err
		})
		if ue, ok := err.(errUser); ok {
			fail(w, 400, string(ue))
		} else if err != nil {
			dbError(w, "예식 만들기", err)
		} else {
			writeJSON(w, 201, map[string]string{"weddingId": id})
		}

	case strings.HasPrefix(r.URL.Path, "/api/my/scenes/") && r.Method == "PUT":
		id := strings.TrimPrefix(r.URL.Path, "/api/my/scenes/")
		var in struct {
			MusicTitle, MusicArtist, Memo string
			IsSkipped                     bool
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			fail(w, 400, "잘못된 요청")
			return
		}
		n, err := a.db.execAs(ctx, acc.ID, `update wedding_scenes set music_title=$1, music_artist=$2, memo=$3, is_skipped=$4
			where wedding_scene_id = $5`, nz(in.MusicTitle), nz(in.MusicArtist), nz(in.Memo), in.IsSkipped, id)
		if err != nil {
			dbError(w, "장면 저장", err)
		} else if n == 0 {
			fail(w, 403, "수정 권한이 없습니다")
		} else {
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	default:
		fail(w, 404, "없는 API")
	}
}

type Couple struct {
	ID        string `json:"accountId"`
	LoginID   string `json:"loginId"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	Role      string `json:"coupleRole"`
	CreatedAt string `json:"createdAt"`
}

func (a *API) couples(w http.ResponseWriter, r *http.Request, acc Account) {
	ctx := r.Context()
	switch {
	case r.URL.Path == "/api/couples/unassigned" && r.Method == "GET":
		out := []Couple{}
		err := a.db.asUser(ctx, acc.ID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select account_id::text, login_id, name, coalesce(phone,''), coalesce(couple_role,''),
				to_char(created_at at time zone 'Asia/Seoul','YYYY-MM-DD HH24:MI') from list_unassigned_couples()`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var c Couple
				if err := rows.Scan(&c.ID, &c.LoginID, &c.Name, &c.Phone, &c.Role, &c.CreatedAt); err != nil {
					return err
				}
				out = append(out, c)
			}
			return rows.Err()
		})
		if err != nil {
			dbError(w, "신랑·신부 조회", err)
			return
		}
		writeJSON(w, 200, out)

	case r.URL.Path == "/api/couples/assign" && r.Method == "POST":
		var in struct {
			HallID, TimeSlotID, WeddingDate, GroomID, BrideID, Title string
			GroomName, GroomPhone, BrideName, BridePhone             string // 화면이 미배정 목록에서 넘겨줌
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.HallID == "" || in.WeddingDate == "" {
			fail(w, 400, "홀과 예식일을 고르세요")
			return
		}
		if in.GroomID == "" && in.BrideID == "" {
			fail(w, 400, "신랑이나 신부를 한 명 이상 고르세요")
			return
		}
		var id string
		err := a.db.asUser(ctx, acc.ID, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `select assign_wedding_booking($1::uuid, $2::uuid, $3::date, $4::uuid, $5::uuid, $6)::text`,
				in.HallID, nz(in.TimeSlotID), in.WeddingDate, nz(in.GroomID), nz(in.BrideID), nz(in.Title)).Scan(&id); err != nil {
				return err
			}
			// 신랑·신부 이름도 예식에 채움
			if _, err := tx.Exec(ctx, `update weddings set groom_name = $2, groom_phone = $3, bride_name = $4, bride_phone = $5
				where wedding_id = $1::uuid`, id, nz(in.GroomName), nz(in.GroomPhone), nz(in.BrideName), nz(in.BridePhone)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "select copy_hall_scenes_to_wedding($1)", id)
			return err
		})
		if err != nil {
			dbError(w, "배정", err)
			return
		}
		writeJSON(w, 201, map[string]string{"weddingId": id})
	default:
		fail(w, 404, "없는 API")
	}
}
