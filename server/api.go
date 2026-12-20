package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type API struct {
	db     *DB
	files  *Files
	secret []byte
}

func tokenSecret(s string) []byte {
	if s == "" {
		b := make([]byte, 32)
		rand.Read(b)
		return b
	}
	return []byte(s)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// /readyz : DB·파일 저장소까지 확인 (배포 후 점검용)
func (a *API) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	st := map[string]string{"db": "없음", "files": "없음"}
	code := 200
	if a.db != nil {
		if err := a.db.pool.Ping(ctx); err != nil {
			st["db"], code = "오류", 503
			log.Printf("readyz db: %v", err)
		} else {
			st["db"] = "ok"
		}
	} else {
		code = 503
	}
	if a.files != nil {
		if err := a.files.check(ctx); err != nil {
			st["files"], code = "오류", 503
			log.Printf("readyz files: %v", err)
		} else {
			st["files"] = "ok"
		}
	}
	writeJSON(w, code, st)
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.db == nil {
		fail(w, 503, "DB가 설정되지 않았습니다")
		return
	}
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/login":
		a.login(w, r)
		return
	case r.Method == "POST" && r.URL.Path == "/api/signup":
		a.signup(w, r)
		return
	}
	acc, ok := a.auth(r)
	if !ok {
		fail(w, 401, "로그인이 필요합니다")
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/api/me":
		a.me(w, r, acc)
	case r.URL.Path == "/api/admin/venues" || strings.HasPrefix(r.URL.Path, "/api/admin/venues/"):
		a.admin(w, r, acc)
	case strings.HasPrefix(r.URL.Path, "/api/admin/accounts") || strings.HasPrefix(r.URL.Path, "/api/admin/types"):
		if acc.Type != "super_admin" {
			fail(w, 403, "슈퍼 관리자만 사용할 수 있습니다")
			return
		}
		a.accounts(w, r, acc)
	case r.URL.Path == "/api/me/photo":
		a.photo(w, r, acc)
	case r.URL.Path == "/api/weddings" || strings.HasPrefix(r.URL.Path, "/api/weddings/"):
		a.weddings(w, r, acc)
	case r.Method == "GET" && r.URL.Path == "/api/venues":
		list, err := a.db.venueOptions(r.Context(), acc.ID)
		if err != nil {
			dbError(w, "예식장 조회", err)
			return
		}
		writeJSON(w, 200, list)
	case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/api/media/"):
		a.media(w, r, acc)
	case strings.HasPrefix(r.URL.Path, "/api/manage/"):
		a.manage(w, r, acc)
	case strings.HasPrefix(r.URL.Path, "/api/my/"):
		a.my(w, r, acc)
	case strings.HasPrefix(r.URL.Path, "/api/couples"):
		a.couples(w, r, acc)
	default:
		fail(w, 404, "없는 API")
	}
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ LoginID, Password string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.LoginID == "" || in.Password == "" {
		fail(w, 400, "아이디와 비밀번호를 입력하세요")
		return
	}
	acc, err := a.db.login(r.Context(), in.LoginID, in.Password)
	if err != nil {
		log.Printf("login: %v", err)
		fail(w, 500, "로그인 처리 오류")
		return
	}
	if acc == nil {
		time.Sleep(500 * time.Millisecond)
		fail(w, 401, "아이디 또는 비밀번호가 맞지 않습니다")
		return
	}
	writeJSON(w, 200, map[string]any{"token": a.sign(*acc), "account": acc})
}

// 토큰 = base64(json) . hmac  (12시간)
func (a *API) sign(acc Account) string {
	b, _ := json.Marshal(map[string]any{"id": acc.ID, "t": acc.Type, "n": acc.Name, "exp": time.Now().Add(12 * time.Hour).Unix()})
	p := base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(p))
	return p + "." + hex.EncodeToString(m.Sum(nil))
}

func (a *API) auth(r *http.Request) (Account, bool) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	p, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return Account{}, false
	}
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(p))
	if !hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(sig)) {
		return Account{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return Account{}, false
	}
	var c struct {
		ID, T, N string
		Exp      int64
	}
	if json.Unmarshal(b, &c) != nil || time.Now().Unix() > c.Exp {
		return Account{}, false
	}
	return Account{ID: c.ID, Type: c.T, Name: c.N}, true
}

var safeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)
