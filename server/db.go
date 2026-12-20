package main

// DB: Supabase "wsk" Postgres 에 직접 연결 (pgx).
// postgres 로 접속하면 RLS를 건너뛰므로, 사용자 요청은 asUser() 안에서
// role authenticated + request.jwt.claims(sub=account_id) 를 걸고 실행합니다 → auth.uid() 가 그 계정이 됨.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct{ pool *pgxpool.Pool }

func openDB(ctx context.Context, url string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 5
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec // 풀러(Supavisor) 호환
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(c, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(c); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool}, nil
}

// 로그인한 계정 권한(RLS 적용)으로 실행
func (d *DB) asUser(ctx context.Context, accountID string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		claims, _ := json.Marshal(map[string]string{"sub": accountID, "role": "authenticated"})
		if _, err := tx.Exec(ctx, "select set_config('role','authenticated',true), set_config('request.jwt.claims',$1,true)", string(claims)); err != nil {
			return err
		}
		return fn(tx)
	})
}

type Account struct {
	ID   string `json:"accountId"`
	Type string `json:"accountType"`
	Name string `json:"name"`
}

// 로그인 확인 (테스트 단계: app_accounts.password 평문 비교. 운영 전 해시로 바꿀 것)
func (d *DB) login(ctx context.Context, loginID, password string) (*Account, error) {
	var a Account
	err := d.pool.QueryRow(ctx, `
		update app_accounts set last_login_at = now()
		 where login_id = $1 and password = $2 and is_active
		returning account_id::text, account_type, coalesce(name,'')`, loginID, password).Scan(&a.ID, &a.Type, &a.Name)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &a, err
}
