package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path"
	"regexp"
	"strconv"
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
	case r.Method == "POST" && r.URL.Path == "/api/upload-url":
		a.uploadURL(w, r, acc)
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

// 사진·영상 업로드용 서명 URL. 키 = weddings/<wedding_id>/<시각>-<파일명>
// (실제 wedding_scenes.media_key 저장은 화면 작업 때 RLS 권한으로 처리)
func (a *API) uploadURL(w http.ResponseWriter, r *http.Request, acc Account) {
	if a.files == nil {
		fail(w, 503, "파일 저장소가 설정되지 않았습니다")
		return
	}
	var in struct{ WeddingID, FileName, Mime string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.WeddingID == "" || in.FileName == "" {
		fail(w, 400, "weddingId, fileName 이 필요합니다")
		return
	}
	if !strings.HasPrefix(in.Mime, "image/") && !strings.HasPrefix(in.Mime, "video/") {
		fail(w, 400, "사진·영상만 올릴 수 있습니다")
		return
	}
	// 이 예식을 수정할 수 있는 사람만 (보기만 하는 멤버는 안 됨)
	ok, err := a.db.canEditWedding(r.Context(), acc.ID, in.WeddingID)
	if err != nil {
		dbError(w, "권한 확인", err)
		return
	}
	if !ok {
		fail(w, 403, "이 예식에 올릴 권한이 없습니다")
		return
	}
	key := fmt.Sprintf("weddings/%s/%s-%s", in.WeddingID, strconv.FormatInt(time.Now().UnixMilli(), 10), safeName.ReplaceAllString(path.Base(in.FileName), "_"))
	u, err := a.files.uploadURL(r.Context(), key, in.Mime)
	if err != nil {
		log.Printf("presign: %v", err)
		fail(w, 500, "업로드 주소를 만들지 못했습니다")
		return
	}
	writeJSON(w, 200, map[string]string{"key": key, "url": u})
}
