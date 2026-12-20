package main

// 웨딩 마스터 (weddings 표) 목록·등록·수정·삭제. 모두 로그인 계정 권한(RLS)으로 실행.
//   GET    /api/weddings            내가 볼 수 있는 예식
//   GET    /api/weddings/{id}
//   POST   /api/weddings            등록 (등록한 사람이 owner 로 자동 등록됨: DB 트리거)
//   PUT    /api/weddings/{id}       수정 (owner/신랑/신부/editor 또는 예식장 관리자)
//   DELETE /api/weddings/{id}       삭제 (owner 만)
//   GET    /api/venues              예식장·홀·시간대 선택 목록

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Wedding struct {
	ID             string `json:"weddingId"`
	Title          string `json:"title"`
	GroomName      string `json:"groomName"`
	BrideName      string `json:"brideName"`
	GroomPhone     string `json:"groomPhone"`
	BridePhone     string `json:"bridePhone"`
	WeddingDate    string `json:"weddingDate"` // 2027-05-01
	WeddingTime    string `json:"weddingTime"` // 13:00
	VenueID        string `json:"venueId"`
	VenueName      string `json:"venueName"`
	HallID         string `json:"hallId"`
	HallName       string `json:"hallName"`
	TimeSlotID     string `json:"timeSlotId"`
	Status         string `json:"status"`
	ExpectedGuests *int   `json:"expectedGuests"`
	Budget         *int64 `json:"budget"`
	Memo           string `json:"memo"`
	UpdatedAt      string `json:"updatedAt"`
}

const weddingCols = `
	w.wedding_id::text, coalesce(w.title,''), coalesce(w.groom_name,''), coalesce(w.bride_name,''),
	coalesce(w.groom_phone,''), coalesce(w.bride_phone,''), coalesce(w.wedding_date::text,''),
	coalesce(to_char(w.wedding_time,'HH24:MI'),''), coalesce(w.venue_id::text,''), coalesce(v.name,''),
	coalesce(w.hall_id::text,''), coalesce(w.hall_name,''), coalesce(w.time_slot_id::text,''),
	coalesce(w.status,''), w.expected_guests, w.budget, coalesce(w.memo,''), to_char(w.updated_at,'YYYY-MM-DD HH24:MI')
	from weddings w left join venues v on v.venue_id = w.venue_id`

func scanWedding(r pgx.Row) (Wedding, error) {
	var w Wedding
	err := r.Scan(&w.ID, &w.Title, &w.GroomName, &w.BrideName, &w.GroomPhone, &w.BridePhone, &w.WeddingDate,
		&w.WeddingTime, &w.VenueID, &w.VenueName, &w.HallID, &w.HallName, &w.TimeSlotID, &w.Status,
		&w.ExpectedGuests, &w.Budget, &w.Memo, &w.UpdatedAt)
	return w, err
}

func (d *DB) listWeddings(ctx context.Context, acc string) ([]Wedding, error) {
	out := []Wedding{}
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "select "+weddingCols+" order by w.wedding_date nulls last, w.wedding_time nulls last limit 500")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			w, err := scanWedding(rows)
			if err != nil {
				return err
			}
			out = append(out, w)
		}
		return rows.Err()
	})
	return out, err
}

func (d *DB) getWedding(ctx context.Context, acc, id string) (*Wedding, error) {
	var out *Wedding
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		w, err := scanWedding(tx.QueryRow(ctx, "select "+weddingCols+" where w.wedding_id = $1", id))
		if err == pgx.ErrNoRows {
			return nil
		}
		out = &w
		return err
	})
	return out, err
}

func nz(s string) any { // 빈 값 → NULL
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

func (w Wedding) args() []any {
	return []any{nz(w.Title), nz(w.GroomName), nz(w.BrideName), nz(w.GroomPhone), nz(w.BridePhone),
		nz(w.WeddingDate), nz(w.WeddingTime), nz(w.VenueID), nz(w.HallID), nz(w.TimeSlotID),
		nz(w.Status), w.ExpectedGuests, w.Budget, nz(w.Memo)}
}

// 홀을 골랐으면 hall_name 은 홀 이름으로 채움 (목록에서 바로 보이게)
const hallNameExpr = `coalesce((select name from venue_halls where hall_id = $9::uuid), $15)`

func (d *DB) createWedding(ctx context.Context, acc string, w Wedding) (string, error) {
	var id string
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			insert into weddings (title, groom_name, bride_name, groom_phone, bride_phone, wedding_date, wedding_time,
			                      venue_id, hall_id, time_slot_id, status, expected_guests, budget, memo, hall_name, created_by)
			values ($1,$2,$3,$4,$5,$6::date,$7::time,$8::uuid,$9::uuid,$10::uuid,coalesce($11,'준비중'),$12,$13,$14,`+hallNameExpr+`, auth.uid())
			returning wedding_id::text`, append(w.args(), nz(w.HallName))...).Scan(&id)
	})
	return id, err
}

func (d *DB) updateWedding(ctx context.Context, acc, id string, w Wedding) (bool, error) {
	var n int64
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, `
			update weddings set title=$1, groom_name=$2, bride_name=$3, groom_phone=$4, bride_phone=$5,
			       wedding_date=$6::date, wedding_time=$7::time, venue_id=$8::uuid, hall_id=$9::uuid, time_slot_id=$10::uuid,
			       status=coalesce($11,'준비중'), expected_guests=$12, budget=$13, memo=$14, hall_name=`+hallNameExpr+`
			 where wedding_id = $16`, append(w.args(), nz(w.HallName), id)...)
		n = t.RowsAffected()
		return err
	})
	return n > 0, err
}

func (d *DB) deleteWedding(ctx context.Context, acc, id string) (bool, error) {
	var n int64
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, "delete from weddings where wedding_id = $1", id)
		n = t.RowsAffected()
		return err
	})
	return n > 0, err
}

// 예식을 수정할 수 있는 계정인지 (owner/신랑/신부/editor 또는 예식장 관리자)
func (d *DB) _canEditWedding(ctx context.Context, acc, id string) (bool, error) {
	var ok bool
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select is_wedding_member($1::uuid, array['owner','groom','bride','editor'])
			or coalesce(wedding_venue_admin($1::uuid), false)`, id).Scan(&ok)
	})
	return ok, err
}

type VenueOpt struct {
	ID    string    `json:"venueId"`
	Name  string    `json:"name"`
	Halls []HallOpt `json:"halls"`
}
type HallOpt struct {
	ID    string    `json:"hallId"`
	Name  string    `json:"name"`
	Slots []SlotOpt `json:"slots"`
}
type SlotOpt struct {
	ID      string `json:"timeSlotId"`
	Label   string `json:"label"`
	Start   string `json:"start"`
	Weekday *int16 `json:"weekday"`
}

func (d *DB) venueOptions(ctx context.Context, acc string) ([]VenueOpt, error) {
	out := []VenueOpt{}
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			select v.venue_id::text, v.name, h.hall_id::text, coalesce(h.name,''),
			       s.time_slot_id::text, coalesce(s.label,''), coalesce(to_char(s.start_time,'HH24:MI'),''), s.weekday
			  from venues v
			  left join venue_halls h on h.venue_id = v.venue_id and h.is_active
			  left join hall_time_slots s on s.hall_id = h.hall_id and s.is_active
			 order by v.name, h.sort_order, h.name, s.weekday nulls first, s.sort_order, s.start_time`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var vid, vname string
			var hid, hname, sid, slabel, sstart *string
			var wd *int16
			if err := rows.Scan(&vid, &vname, &hid, &hname, &sid, &slabel, &sstart, &wd); err != nil {
				return err
			}
			if len(out) == 0 || out[len(out)-1].ID != vid {
				out = append(out, VenueOpt{ID: vid, Name: vname, Halls: []HallOpt{}})
			}
			v := &out[len(out)-1]
			if hid == nil {
				continue
			}
			if len(v.Halls) == 0 || v.Halls[len(v.Halls)-1].ID != *hid {
				v.Halls = append(v.Halls, HallOpt{ID: *hid, Name: *hname, Slots: []SlotOpt{}})
			}
			h := &v.Halls[len(v.Halls)-1]
			if sid != nil {
				h.Slots = append(h.Slots, SlotOpt{ID: *sid, Label: *slabel, Start: *sstart, Weekday: wd})
			}
		}
		return rows.Err()
	})
	return out, err
}

// DB 오류를 화면용 문장으로
func dbError(w http.ResponseWriter, what string, err error) {
	if errors.Is(err, errInactive) {
		fail(w, 401, "사용할 수 없는 계정입니다. 다시 로그인하세요")
		return
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "42501":
			fail(w, 403, "권한이 없습니다")
			return
		case "23505":
			fail(w, 409, "같은 날짜·홀·시간에 이미 예식이 있습니다")
			return
		case "22P02", "22007", "22008", "23514", "23503":
			fail(w, 400, "입력값을 확인해 주세요 ("+pe.Message+")")
			return
		case "P0001":
			fail(w, 409, pe.Message) // 트리거가 보낸 안내 (중복 예약 등)
			return
		}
	}
	log.Printf("%s: %v", what, err)
	fail(w, 500, what+" 중 오류가 발생했습니다")
}

func (a *API) weddings(w http.ResponseWriter, r *http.Request, acc Account) {
	ctx := r.Context()
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/weddings"), "/")
	read := func() (Wedding, bool) {
		var in Wedding
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			fail(w, 400, "잘못된 요청")
			return in, false
		}
		if strings.TrimSpace(in.GroomName) == "" && strings.TrimSpace(in.BrideName) == "" && strings.TrimSpace(in.Title) == "" {
			fail(w, 400, "제목이나 신랑·신부 이름을 입력하세요")
			return in, false
		}
		return in, true
	}
	switch {
	case id == "" && r.Method == "GET":
		list, err := a.db.listWeddings(ctx, acc.ID)
		if err != nil {
			dbError(w, "목록 조회", err)
			return
		}
		writeJSON(w, 200, list)
	case id == "" && r.Method == "POST":
		in, ok := read()
		if !ok {
			return
		}
		nid, err := a.db.createWedding(ctx, acc.ID, in)
		if err != nil {
			dbError(w, "등록", err)
			return
		}
		writeJSON(w, 201, map[string]string{"weddingId": nid})
	case id != "" && r.Method == "GET":
		x, err := a.db.getWedding(ctx, acc.ID, id)
		if err != nil {
			dbError(w, "조회", err)
		} else if x == nil {
			fail(w, 404, "없거나 볼 권한이 없는 예식입니다")
		} else {
			writeJSON(w, 200, x)
		}
	case id != "" && r.Method == "PUT":
		in, ok := read()
		if !ok {
			return
		}
		done, err := a.db.updateWedding(ctx, acc.ID, id, in)
		if err != nil {
			dbError(w, "수정", err)
		} else if !done {
			fail(w, 403, "없거나 수정 권한이 없는 예식입니다")
		} else {
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	case id != "" && r.Method == "DELETE":
		done, err := a.db.deleteWedding(ctx, acc.ID, id)
		if err != nil {
			dbError(w, "삭제", err)
		} else if !done {
			fail(w, 403, "없거나 삭제 권한이 없는 예식입니다 (owner 만 삭제 가능)")
		} else {
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	default:
		fail(w, 405, "지원하지 않는 요청")
	}
}
