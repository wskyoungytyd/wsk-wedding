package main

// 슈퍼 관리자: 계정·권한 유형 관리
//   GET  /api/admin/accounts            전체 계정
//   POST /api/admin/accounts            계정 만들기 {loginId, password, name, phone, email, accountType}
//   PUT  /api/admin/accounts/{id}       수정 {name, phone, email, accountType, isActive, password(비우면 유지)}
//   GET  /api/admin/types               권한 유형
//   POST /api/admin/types               추가 {accountType, label, description, sortOrder}
//   PUT  /api/admin/types/{code}        수정
//   DELETE /api/admin/types/{code}      삭제 (기본 유형·사용 중인 유형은 불가)

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type AccountRow struct {
	ID         string   `json:"accountId"`
	LoginID    string   `json:"loginId"`
	Name       string   `json:"name"`
	Phone      string   `json:"phone"`
	Email      string   `json:"email"`
	Type       string   `json:"accountType"`
	CoupleRole string   `json:"coupleRole"`
	Active     bool     `json:"isActive"`
	LastLogin  string   `json:"lastLoginAt"`
	CreatedAt  string   `json:"createdAt"`
	Venues     []string `json:"venues"`
	Weddings   int      `json:"weddingCount"`
	HasPhoto   bool     `json:"hasPhoto"`
}

type AccountType struct {
	Code        string `json:"accountType"`
	Label       string `json:"label"`
	Description string `json:"description"`
	SortOrder   int    `json:"sortOrder"`
	Builtin     bool   `json:"isBuiltin"`
	Count       int    `json:"accountCount"`
}

func (a *API) accounts(w http.ResponseWriter, r *http.Request, acc Account) {
	ctx := r.Context()
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/"), "/")
	p := strings.Split(rest, "/")
	kind, id := p[0], ""
	if len(p) > 1 {
		id = p[1]
	}
	decode := func(v any) bool {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(v); err != nil {
			fail(w, 400, "잘못된 요청")
			return false
		}
		return true
	}
	result := func(n int64, err error, what string) {
		if err != nil {
			dbError(w, what, err)
		} else if n == 0 {
			fail(w, 403, "없거나 바꿀 수 없는 대상입니다")
		} else {
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	}

	switch {
	case kind == "accounts" && id == "" && r.Method == "GET":
		out := []AccountRow{}
		err := a.db.asUser(ctx, acc.ID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				select c.account_id::text, c.login_id, c.name, coalesce(c.phone,''), coalesce(c.email,''), c.account_type,
				       coalesce(c.couple_role,''), c.is_active,
				       coalesce(to_char(c.last_login_at at time zone 'Asia/Seoul','YYYY-MM-DD HH24:MI'),''),
				       to_char(c.created_at at time zone 'Asia/Seoul','YYYY-MM-DD HH24:MI'),
				       coalesce((select array_agg(v.name order by v.name) from venue_admins va join venues v using (venue_id) where va.account_id = c.account_id), '{}'),
				       (select count(*) from wedding_members m where m.account_id = c.account_id)::int,
				       c.photo_key is not null
				  from app_accounts c order by c.account_type, c.login_id`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var x AccountRow
				if err := rows.Scan(&x.ID, &x.LoginID, &x.Name, &x.Phone, &x.Email, &x.Type, &x.CoupleRole, &x.Active,
					&x.LastLogin, &x.CreatedAt, &x.Venues, &x.Weddings, &x.HasPhoto); err != nil {
					return err
				}
				out = append(out, x)
			}
			return rows.Err()
		})
		if err != nil {
			dbError(w, "계정 조회", err)
			return
		}
		writeJSON(w, 200, out)

	case kind == "accounts" && id == "" && r.Method == "POST":
		var in struct{ LoginID, Password, Name, Phone, Email, AccountType, CoupleRole string }
		if !decode(&in) {
			return
		}
		in.LoginID = strings.TrimSpace(in.LoginID)
		if !loginIDRe.MatchString(in.LoginID) || in.Password == "" || strings.TrimSpace(in.Name) == "" {
			fail(w, 400, "아이디(영문·숫자 4~30자), 비밀번호, 이름을 입력하세요")
			return
		}
		nid, err := a.db.insertAs(ctx, acc.ID, `insert into app_accounts (login_id, password, account_type, name, phone, email, couple_role)
			values ($1,$2,$3,$4,$5,$6,$7) returning account_id::text`,
			in.LoginID, in.Password, in.AccountType, strings.TrimSpace(in.Name), nz(in.Phone), nz(in.Email), nz(in.CoupleRole))
		if err != nil {
			if strings.Contains(err.Error(), "23505") {
				fail(w, 409, "이미 쓰고 있는 아이디입니다")
				return
			}
			dbError(w, "계정 만들기", err)
			return
		}
		writeJSON(w, 201, map[string]string{"accountId": nid})

	case kind == "accounts" && id != "" && r.Method == "PUT":
		var in struct {
			Name, Phone, Email, AccountType, Password, CoupleRole string
			IsActive                                              bool
		}
		if !decode(&in) {
			return
		}
		if id == acc.ID {
			fail(w, 400, "자기 계정은 여기서 바꿀 수 없습니다")
			return
		}
		n, err := a.db.execAs(ctx, acc.ID, `update app_accounts set name = $1, phone = $2, email = $3, account_type = $4,
			is_active = $5, password = coalesce($6, password), couple_role = $7 where account_id = $8`,
			strings.TrimSpace(in.Name), nz(in.Phone), nz(in.Email), in.AccountType, in.IsActive, nz(in.Password), nz(in.CoupleRole), id)
		result(n, err, "계정 수정")

	case kind == "types" && id == "" && r.Method == "GET":
		out := []AccountType{}
		err := a.db.asUser(ctx, acc.ID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select t.account_type, t.label, coalesce(t.description,''), t.sort_order, t.is_builtin,
				(select count(*) from app_accounts c where c.account_type = t.account_type)::int
				from account_types t order by t.sort_order, t.account_type`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var t AccountType
				if err := rows.Scan(&t.Code, &t.Label, &t.Description, &t.SortOrder, &t.Builtin, &t.Count); err != nil {
					return err
				}
				out = append(out, t)
			}
			return rows.Err()
		})
		if err != nil {
			dbError(w, "권한 유형 조회", err)
			return
		}
		writeJSON(w, 200, out)

	case kind == "types" && (r.Method == "POST" || r.Method == "PUT"):
		var in AccountType
		if !decode(&in) {
			return
		}
		if strings.TrimSpace(in.Label) == "" {
			fail(w, 400, "이름을 입력하세요")
			return
		}
		if r.Method == "POST" {
			_, err := a.db.insertAs(ctx, acc.ID, `insert into account_types (account_type, label, description, sort_order)
				values ($1,$2,$3,$4) returning account_type`, strings.TrimSpace(in.Code), in.Label, nz(in.Description), in.SortOrder)
			if err != nil {
				dbError(w, "권한 유형 추가", err)
				return
			}
			writeJSON(w, 201, map[string]bool{"ok": true})
		} else {
			n, err := a.db.execAs(ctx, acc.ID, `update account_types set label = $1, description = $2, sort_order = $3 where account_type = $4`,
				in.Label, nz(in.Description), in.SortOrder, id)
			result(n, err, "권한 유형 수정")
		}

	case kind == "types" && id != "" && r.Method == "DELETE":
		n, err := a.db.execAs(ctx, acc.ID, `delete from account_types t where t.account_type = $1 and not t.is_builtin
			and not exists (select 1 from app_accounts c where c.account_type = t.account_type)`, id)
		if err == nil && n == 0 {
			fail(w, 400, "기본 유형이거나 쓰고 있는 계정이 있어 삭제할 수 없습니다")
			return
		}
		result(n, err, "권한 유형 삭제")
	default:
		fail(w, 404, "없는 API")
	}
}
