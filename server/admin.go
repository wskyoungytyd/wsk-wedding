package main

// 슈퍼 관리자 (account_type = super_admin) 전용: 예식장 등록·수정·삭제, 예식장 관리자 지정.
// 서버에서 계정 종류를 먼저 확인하고, DB에서도 RLS(is_super_admin)로 한 번 더 막습니다.
//   GET    /api/admin/venues                       예식장 + 관리자 목록
//   POST   /api/admin/venues                       등록
//   PUT    /api/admin/venues/{id}                  수정
//   DELETE /api/admin/venues/{id}                  삭제
//   POST   /api/admin/venues/{id}/admins           관리자 지정 {loginId, password?, name?, phone?, role}
//                                                  (아이디가 없으면 venue_admin 계정을 새로 만듦)
//   DELETE /api/admin/venues/{id}/admins/{acc}     관리자 해제

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type Venue struct {
	ID            string       `json:"venueId"`
	Name          string       `json:"name"`
	VenueType     string       `json:"venueType"`
	Region        string       `json:"region"`
	District      string       `json:"district"`
	Address       string       `json:"address"`
	AddressDetail string       `json:"addressDetail"`
	Phone         string       `json:"phone"`
	WebsiteURL    string       `json:"websiteUrl"`
	ManagerName   string       `json:"managerName"`
	ManagerPhone  string       `json:"managerPhone"`
	MealType      string       `json:"mealType"`
	MealPrice     *int         `json:"mealPrice"`
	RentalFee     *int         `json:"rentalFee"`
	MinGuarantee  *int         `json:"minGuarantee"`
	MaxCapacity   *int         `json:"maxCapacity"`
	ParkingInfo   string       `json:"parkingInfo"`
	Memo          string       `json:"memo"`
	UpdatedAt     string       `json:"updatedAt"`
	HallCount     int          `json:"hallCount"`
	WeddingCount  int          `json:"weddingCount"`
	Admins        []VenueAdmin `json:"admins"`
}

type VenueAdmin struct {
	AccountID string `json:"accountId"`
	LoginID   string `json:"loginId"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	Role      string `json:"role"`
	Active    bool   `json:"isActive"`
}

func (v Venue) args() []any {
	return []any{nz(v.Name), nz(v.VenueType), nz(v.Region), nz(v.District), nz(v.Address), nz(v.AddressDetail),
		nz(v.Phone), nz(v.WebsiteURL), nz(v.ManagerName), nz(v.ManagerPhone), nz(v.MealType),
		v.MealPrice, v.RentalFee, v.MinGuarantee, v.MaxCapacity, nz(v.ParkingInfo), nz(v.Memo)}
}

func (d *DB) adminVenues(ctx context.Context, acc string) ([]Venue, error) {
	out := []Venue{}
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			select v.venue_id::text, v.name, coalesce(v.venue_type,''), coalesce(v.region,''), coalesce(v.district,''),
			       coalesce(v.address,''), coalesce(v.address_detail,''), coalesce(v.phone,''), coalesce(v.website_url,''),
			       coalesce(v.manager_name,''), coalesce(v.manager_phone,''), coalesce(v.meal_type,''),
			       v.meal_price, v.rental_fee, v.min_guarantee, v.max_capacity, coalesce(v.parking_info,''), coalesce(v.memo,''),
			       to_char(coalesce(v.updated_at, v.created_at),'YYYY-MM-DD HH24:MI'),
			       (select count(*) from venue_halls h where h.venue_id = v.venue_id)::int,
			       (select count(*) from weddings w where w.venue_id = v.venue_id)::int,
			       coalesce((select json_agg(json_build_object('accountId', a.account_id, 'loginId', c.login_id, 'name', coalesce(c.name,''),
			                  'phone', coalesce(c.phone,''), 'role', a.role, 'isActive', c.is_active) order by a.role desc, c.login_id)
			                 from venue_admins a join app_accounts c on c.account_id = a.account_id where a.venue_id = v.venue_id), '[]')
			  from venues v order by v.name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v Venue
			var admins []byte
			if err := rows.Scan(&v.ID, &v.Name, &v.VenueType, &v.Region, &v.District, &v.Address, &v.AddressDetail, &v.Phone,
				&v.WebsiteURL, &v.ManagerName, &v.ManagerPhone, &v.MealType, &v.MealPrice, &v.RentalFee, &v.MinGuarantee,
				&v.MaxCapacity, &v.ParkingInfo, &v.Memo, &v.UpdatedAt, &v.HallCount, &v.WeddingCount, &admins); err != nil {
				return err
			}
			if err := json.Unmarshal(admins, &v.Admins); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

const venueCols = `name, venue_type, region, district, address, address_detail, phone, website_url,
	manager_name, manager_phone, meal_type, meal_price, rental_fee, min_guarantee, max_capacity, parking_info, memo`

func (d *DB) createVenue(ctx context.Context, acc string, v Venue) (string, error) {
	var id string
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `insert into venues (`+venueCols+`, created_by)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17, auth.uid()) returning venue_id::text`, v.args()...).Scan(&id)
	})
	return id, err
}

func (d *DB) updateVenue(ctx context.Context, acc, id string, v Venue) (bool, error) {
	var n int64
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, `update venues set (`+venueCols+`) =
			($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) where venue_id = $18`, append(v.args(), id)...)
		n = t.RowsAffected()
		return err
	})
	return n > 0, err
}

func (d *DB) deleteVenue(ctx context.Context, acc, id string) (bool, error) {
	var n int64
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, "delete from venues where venue_id = $1", id)
		n = t.RowsAffected()
		return err
	})
	return n > 0, err
}

type adminIn struct {
	LoginID, Password, Name, Phone, Role string
}

// 아이디가 있으면 그 계정을, 없으면 venue_admin 계정을 새로 만들어 예식장 관리자로 지정
func (d *DB) addVenueAdmin(ctx context.Context, acc, venueID string, in adminIn) (created bool, err error) {
	err = d.asUser(ctx, acc, func(tx pgx.Tx) error {
		var accountID, typ string
		e := tx.QueryRow(ctx, "select account_id::text, account_type from app_accounts where login_id = $1", in.LoginID).Scan(&accountID, &typ)
		if e == pgx.ErrNoRows {
			if strings.TrimSpace(in.Password) == "" {
				return errUser("새 계정이라 비밀번호가 필요합니다")
			}
			if strings.TrimSpace(in.Name) == "" {
				in.Name = in.LoginID // 이름은 필수 칸
			}
			if e := tx.QueryRow(ctx, `insert into app_accounts (login_id, password, account_type, name, phone)
				values ($1, $2, 'venue_admin', $3, $4) returning account_id::text`,
				in.LoginID, in.Password, nz(in.Name), nz(in.Phone)).Scan(&accountID); e != nil {
				return e
			}
			created = true
		} else if e != nil {
			return e
		} else if typ != "venue_admin" {
			return errUser("이 아이디는 예식장 관리자 계정이 아닙니다 (" + typ + ")")
		}
		_, e = tx.Exec(ctx, `insert into venue_admins (venue_id, account_id, role) values ($1, $2, $3)
			on conflict (venue_id, account_id) do update set role = excluded.role`, venueID, accountID, in.Role)
		return e
	})
	return
}

func (d *DB) removeVenueAdmin(ctx context.Context, acc, venueID, accountID string) (bool, error) {
	var n int64
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, "delete from venue_admins where venue_id = $1 and account_id = $2", venueID, accountID)
		n = t.RowsAffected()
		return err
	})
	return n > 0, err
}

type errUser string

func (e errUser) Error() string { return string(e) }

func (a *API) admin(w http.ResponseWriter, r *http.Request, acc Account) {
	if acc.Type != "super_admin" {
		fail(w, 403, "슈퍼 관리자만 사용할 수 있습니다")
		return
	}
	ctx := r.Context()
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/venues"), "/"), "/")
	if parts[0] == "" {
		parts = nil
	}
	readVenue := func() (Venue, bool) {
		var v Venue
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&v); err != nil {
			fail(w, 400, "잘못된 요청")
			return v, false
		}
		if strings.TrimSpace(v.Name) == "" {
			fail(w, 400, "예식장 이름을 입력하세요")
			return v, false
		}
		return v, true
	}
	ok := func() { writeJSON(w, 200, map[string]bool{"ok": true}) }
	switch {
	case len(parts) == 0 && r.Method == "GET":
		list, err := a.db.adminVenues(ctx, acc.ID)
		if err != nil {
			dbError(w, "예식장 조회", err)
			return
		}
		writeJSON(w, 200, list)
	case len(parts) == 0 && r.Method == "POST":
		v, good := readVenue()
		if !good {
			return
		}
		id, err := a.db.createVenue(ctx, acc.ID, v)
		if err != nil {
			dbError(w, "예식장 등록", err)
			return
		}
		writeJSON(w, 201, map[string]string{"venueId": id})
	case len(parts) == 1 && r.Method == "PUT":
		v, good := readVenue()
		if !good {
			return
		}
		if done, err := a.db.updateVenue(ctx, acc.ID, parts[0], v); err != nil {
			dbError(w, "예식장 수정", err)
		} else if !done {
			fail(w, 404, "없는 예식장입니다")
		} else {
			ok()
		}
	case len(parts) == 1 && r.Method == "DELETE":
		if done, err := a.db.deleteVenue(ctx, acc.ID, parts[0]); err != nil {
			dbError(w, "예식장 삭제", err)
		} else if !done {
			fail(w, 404, "없는 예식장입니다")
		} else {
			ok()
		}
	case len(parts) == 2 && parts[1] == "admins" && r.Method == "POST":
		var in adminIn
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil || strings.TrimSpace(in.LoginID) == "" {
			fail(w, 400, "아이디를 입력하세요")
			return
		}
		in.LoginID = strings.TrimSpace(in.LoginID)
		if in.Role != "owner" {
			in.Role = "manager"
		}
		created, err := a.db.addVenueAdmin(ctx, acc.ID, parts[0], in)
		if ue, isUser := err.(errUser); isUser {
			fail(w, 400, string(ue))
		} else if err != nil {
			dbError(w, "관리자 지정", err)
		} else {
			writeJSON(w, 200, map[string]bool{"ok": true, "created": created})
		}
	case len(parts) == 3 && parts[1] == "admins" && r.Method == "DELETE":
		if done, err := a.db.removeVenueAdmin(ctx, acc.ID, parts[0], parts[2]); err != nil {
			dbError(w, "관리자 해제", err)
		} else if !done {
			fail(w, 404, "지정되어 있지 않은 관리자입니다")
		} else {
			ok()
		}
	default:
		fail(w, 404, "없는 API")
	}
}
