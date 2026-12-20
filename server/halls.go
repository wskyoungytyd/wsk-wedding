package main

// 예식장 → 홀 → {시간대, 기본 장면} 관리. 권한은 DB RLS (예식장 관리자 또는 슈퍼 관리자).
//   GET    /api/manage/venues/{venueId}/halls      홀 + 시간대 + 기본 장면(샘플 파일 URL 포함)
//   POST   /api/manage/halls   PUT/DELETE /api/manage/halls/{id}
//   POST   /api/manage/slots   PUT/DELETE /api/manage/slots/{id}
//   POST   /api/manage/scenes  PUT/DELETE /api/manage/scenes/{id}

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type Hall struct {
	ID              string      `json:"hallId"`
	VenueID         string      `json:"venueId"`
	Name            string      `json:"name"`
	Floor           string      `json:"floor"`
	CeremonyType    string      `json:"ceremonyType"`
	CeremonyMinutes *int        `json:"ceremonyMinutes"`
	IntervalMinutes *int        `json:"intervalMinutes"`
	SeatedCapacity  *int        `json:"seatedCapacity"`
	MinGuarantee    *int        `json:"minGuarantee"`
	MaxCapacity     *int        `json:"maxCapacity"`
	RentalFee       *int        `json:"rentalFee"`
	MealPrice       *int        `json:"mealPrice"`
	Mood            string      `json:"mood"`
	IsActive        *bool       `json:"isActive"`
	SortOrder       *int        `json:"sortOrder"`
	Memo            string      `json:"memo"`
	Slots           []Slot      `json:"slots"`
	Scenes          []HallScene `json:"scenes"`
}

type Slot struct {
	ID        string `json:"timeSlotId"`
	HallID    string `json:"hallId"`
	Weekday   *int   `json:"weekday"` // null = 매일, 0=일 ~ 6=토
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
	Label     string `json:"label"`
	IsActive  *bool  `json:"isActive"`
	SortOrder *int   `json:"sortOrder"`
}

type HallScene struct {
	ID              string `json:"hallSceneId"`
	HallID          string `json:"hallId"`
	Seq             *int   `json:"seq"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	StartOffsetMin  *int   `json:"startOffsetMin"`
	DurationMin     *int   `json:"durationMin"`
	MusicTitle      string `json:"musicTitle"`
	MusicArtist     string `json:"musicArtist"`
	Performer       string `json:"performer"`
	Lighting        string `json:"lighting"`
	Props           string `json:"props"`
	IsOptional      bool   `json:"isOptional"`
	Memo            string `json:"memo"`
	MediaType       string `json:"mediaType"` // photo | video
	MaxMediaSeconds *int   `json:"maxMediaSeconds"`
	SampleKey       string `json:"sampleKey"`
	SampleURL       string `json:"sampleUrl"`
}

func (d *DB) hallsOf(ctx context.Context, acc, venueID string) ([]Hall, error) {
	out := []Hall{}
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		var raw []byte
		err := tx.QueryRow(ctx, `
			select coalesce(json_agg(json_build_object(
			  'hallId', h.hall_id, 'venueId', h.venue_id, 'name', h.name, 'floor', coalesce(h.floor,''),
			  'ceremonyType', coalesce(h.ceremony_type,''), 'ceremonyMinutes', h.ceremony_minutes, 'intervalMinutes', h.interval_minutes,
			  'seatedCapacity', h.seated_capacity, 'minGuarantee', h.min_guarantee, 'maxCapacity', h.max_capacity,
			  'rentalFee', h.rental_fee, 'mealPrice', h.meal_price, 'mood', coalesce(h.mood,''), 'isActive', h.is_active,
			  'sortOrder', h.sort_order, 'memo', coalesce(h.memo,''),
			  'slots', coalesce((select json_agg(json_build_object('timeSlotId', s.time_slot_id, 'hallId', s.hall_id, 'weekday', s.weekday,
			      'startTime', to_char(s.start_time,'HH24:MI'), 'endTime', coalesce(to_char(s.end_time,'HH24:MI'),''), 'label', coalesce(s.label,''),
			      'isActive', s.is_active, 'sortOrder', s.sort_order) order by s.weekday nulls first, s.start_time, s.sort_order)
			    from hall_time_slots s where s.hall_id = h.hall_id), '[]'),
			  'scenes', coalesce((select json_agg(json_build_object('hallSceneId', c.hall_scene_id, 'hallId', c.hall_id, 'seq', c.seq,
			      'name', c.name, 'description', coalesce(c.description,''), 'startOffsetMin', c.start_offset_min, 'durationMin', c.duration_min,
			      'musicTitle', coalesce(c.music_title,''), 'musicArtist', coalesce(c.music_artist,''), 'performer', coalesce(c.performer,''),
			      'lighting', coalesce(c.lighting,''), 'props', coalesce(c.props,''), 'isOptional', c.is_optional, 'memo', coalesce(c.memo,''),
			      'mediaType', c.media_type, 'maxMediaSeconds', c.max_media_seconds, 'sampleKey', coalesce(c.sample_media_key,'')) order by c.seq)
			    from hall_scenes c where c.hall_id = h.hall_id), '[]')
			) order by h.sort_order, h.name), '[]')
			from venue_halls h where h.venue_id = $1`, venueID).Scan(&raw)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, &out)
	})
	return out, err
}

func intOr(p *int, d int) int {
	if p == nil {
		return d
	}
	return *p
}
func boolOr(p *bool, d bool) bool {
	if p == nil {
		return d
	}
	return *p
}

// 한 줄 SQL 실행 + 영향받은 행 수
func (d *DB) execAs(ctx context.Context, acc, sql string, args ...any) (int64, error) {
	var n int64
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, sql, args...)
		n = t.RowsAffected()
		return err
	})
	return n, err
}

func (d *DB) insertAs(ctx context.Context, acc, sql string, args ...any) (string, error) {
	var id string
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error { return tx.QueryRow(ctx, sql, args...).Scan(&id) })
	return id, err
}

func (a *API) manage(w http.ResponseWriter, r *http.Request, acc Account) {
	ctx := r.Context()
	p := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/manage/"), "/"), "/")
	kind, id := p[0], ""
	if len(p) > 1 {
		id = p[1]
	}
	decode := func(v any) bool {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
			fail(w, 400, "잘못된 요청")
			return false
		}
		return true
	}
	done := func(n int64, err error, what string) {
		if err != nil {
			dbError(w, what, err)
		} else if n == 0 {
			fail(w, 403, "없거나 권한이 없습니다")
		} else {
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	}
	created := func(nid string, err error, what string) {
		if err != nil {
			dbError(w, what, err)
		} else {
			writeJSON(w, 201, map[string]string{"id": nid})
		}
	}

	switch {
	// 내가 관리하는 예식장
	case kind == "my-venues" && r.Method == "GET":
		out := []map[string]string{}
		err := a.db.asUser(ctx, acc.ID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select venue_id::text, name from venues where is_venue_admin(venue_id) or is_super_admin() order by name`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id, name string
				if err := rows.Scan(&id, &name); err != nil {
					return err
				}
				out = append(out, map[string]string{"venueId": id, "name": name})
			}
			return rows.Err()
		})
		if err != nil {
			dbError(w, "예식장 조회", err)
			return
		}
		writeJSON(w, 200, out)

	// 홀 목록
	case kind == "venues" && len(p) == 3 && p[2] == "halls" && r.Method == "GET":
		halls, err := a.db.hallsOf(ctx, acc.ID, id)
		if err != nil {
			dbError(w, "홀 조회", err)
			return
		}
		if a.files != nil {
			for i := range halls {
				for j, s := range halls[i].Scenes {
					if s.SampleKey != "" {
						halls[i].Scenes[j].SampleURL, _ = a.files.downloadURL(ctx, s.SampleKey)
					}
				}
			}
		}
		writeJSON(w, 200, halls)

	// 홀
	case kind == "halls" && (r.Method == "POST" || r.Method == "PUT"):
		var h Hall
		if !decode(&h) {
			return
		}
		if strings.TrimSpace(h.Name) == "" {
			fail(w, 400, "홀 이름을 입력하세요")
			return
		}
		args := []any{nz(h.Name), nz(h.Floor), nz(h.CeremonyType), h.CeremonyMinutes, h.IntervalMinutes, h.SeatedCapacity,
			h.MinGuarantee, h.MaxCapacity, h.RentalFee, h.MealPrice, nz(h.Mood), boolOr(h.IsActive, true), intOr(h.SortOrder, 0), nz(h.Memo)}
		const cols = `name, floor, ceremony_type, ceremony_minutes, interval_minutes, seated_capacity, min_guarantee, max_capacity,
			rental_fee, meal_price, mood, is_active, sort_order, memo`
		if r.Method == "POST" {
			nid, err := a.db.insertAs(ctx, acc.ID, `insert into venue_halls (`+cols+`, venue_id)
				values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) returning hall_id::text`, append(args, h.VenueID)...)
			created(nid, err, "홀 등록")
		} else {
			n, err := a.db.execAs(ctx, acc.ID, `update venue_halls set (`+cols+`) =
				($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) where hall_id = $15`, append(args, id)...)
			done(n, err, "홀 수정")
		}
	case kind == "halls" && r.Method == "DELETE":
		n, err := a.db.execAs(ctx, acc.ID, "delete from venue_halls where hall_id = $1", id)
		done(n, err, "홀 삭제")

	// 시간대
	case kind == "slots" && (r.Method == "POST" || r.Method == "PUT"):
		var s Slot
		if !decode(&s) {
			return
		}
		if s.StartTime == "" {
			fail(w, 400, "시작 시간을 입력하세요")
			return
		}
		args := []any{s.Weekday, s.StartTime, nz(s.EndTime), nz(s.Label), boolOr(s.IsActive, true), intOr(s.SortOrder, 0)}
		if r.Method == "POST" {
			nid, err := a.db.insertAs(ctx, acc.ID, `insert into hall_time_slots (weekday, start_time, end_time, label, is_active, sort_order, hall_id)
				values ($1, $2::time, $3::time, $4, $5, $6, $7) returning time_slot_id::text`, append(args, s.HallID)...)
			created(nid, err, "시간대 등록")
		} else {
			n, err := a.db.execAs(ctx, acc.ID, `update hall_time_slots set weekday=$1, start_time=$2::time, end_time=$3::time, label=$4,
				is_active=$5, sort_order=$6 where time_slot_id = $7`, append(args, id)...)
			done(n, err, "시간대 수정")
		}
	case kind == "slots" && r.Method == "DELETE":
		n, err := a.db.execAs(ctx, acc.ID, "delete from hall_time_slots where time_slot_id = $1", id)
		done(n, err, "시간대 삭제")

	// 기본 장면
	case kind == "scenes" && (r.Method == "POST" || r.Method == "PUT"):
		var s HallScene
		if !decode(&s) {
			return
		}
		if strings.TrimSpace(s.Name) == "" {
			fail(w, 400, "장면 이름을 입력하세요")
			return
		}
		if s.MediaType != "video" {
			s.MediaType = "photo"
		}
		args := []any{nz(s.Name), nz(s.Description), s.StartOffsetMin, s.DurationMin, nz(s.MusicTitle), nz(s.MusicArtist),
			nz(s.Performer), nz(s.Lighting), nz(s.Props), s.IsOptional, nz(s.Memo), s.MediaType, s.MaxMediaSeconds}
		const cols = `name, description, start_offset_min, duration_min, music_title, music_artist, performer, lighting, props,
			is_optional, memo, media_type, max_media_seconds`
		if r.Method == "POST" {
			nid, err := a.db.insertAs(ctx, acc.ID, `insert into hall_scenes (`+cols+`, hall_id, seq)
				values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,
				        coalesce($15, (select coalesce(max(seq),0)+1 from hall_scenes where hall_id = $14::uuid)))
				returning hall_scene_id::text`, append(args, s.HallID, s.Seq)...)
			created(nid, err, "장면 등록")
		} else {
			n, err := a.db.execAs(ctx, acc.ID, `update hall_scenes set (`+cols+`) =
				($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13), seq = coalesce($14, seq) where hall_scene_id = $15`, append(args, s.Seq, id)...)
			done(n, err, "장면 수정")
		}
	case kind == "scenes" && r.Method == "DELETE":
		var old string
		err := a.db.asUser(ctx, acc.ID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "delete from hall_scenes where hall_scene_id = $1 returning coalesce(sample_media_key,'')", id).Scan(&old)
		})
		if err == pgx.ErrNoRows {
			fail(w, 403, "없거나 권한이 없습니다")
			return
		}
		if err != nil {
			dbError(w, "장면 삭제", err)
			return
		}
		if old != "" && a.files != nil {
			a.files.remove(context.Background(), old)
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		fail(w, 404, "없는 API")
	}
}
