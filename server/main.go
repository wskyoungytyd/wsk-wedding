// 웨딩 일정 서비스 서버 (Go, Fly.io 배포용)
//
//	· web/ 폴더의 화면 파일을 보여주고
//	· /api/* 로 로그인과 데이터 처리 (DB = Supabase "wsk" Postgres, 파일 = Fly Tigris)
//
// 환경변수 (Fly에서는 `fly secrets set 이름=값`, 저장소에는 절대 넣지 않음)
//
//	DATABASE_URL        postgres://postgres.hqdfxxcefwyxbdspbrvz:비밀번호@aws-1-ap-southeast-1.pooler.supabase.com:5432/postgres?sslmode=require
//	TOKEN_SECRET        아무 긴 임의 문자열 (바꾸면 전원 로그아웃)
//	AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, AWS_ENDPOINT_URL_S3, AWS_REGION, BUCKET_NAME
//	                    ← `fly storage create` 가 자동으로 넣어 줌 (Tigris)
//	SITE_DIR (기본 ../web), PORT (기본 8080), APP_ENV=production (필수값 검사)
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func env(k string) string { return strings.TrimSpace(os.Getenv(k)) }

func main() {
	prod := env("APP_ENV") == "production"
	if prod {
		var miss []string
		for _, k := range []string{"DATABASE_URL", "TOKEN_SECRET"} {
			if env(k) == "" {
				miss = append(miss, k)
			}
		}
		if len(miss) > 0 {
			log.Fatalf("필수 환경변수 없음: %s  →  fly secrets set %s=...", strings.Join(miss, ", "), miss[0])
		}
	}

	root := env("SITE_DIR")
	if root == "" {
		root = "../web"
	}
	root, _ = filepath.Abs(root)

	ctx := context.Background()
	var db *DB
	if u := env("DATABASE_URL"); u != "" {
		var err error
		if db, err = openDB(ctx, u); err != nil {
			log.Fatalf("DB 연결 실패: %v", err)
		}
		log.Printf("DB: 연결됨")
	} else {
		log.Printf("DB: DATABASE_URL 없음 (API는 503)")
	}

	files, err := openFiles(ctx)
	if err != nil {
		log.Printf("파일 저장소(Tigris) 설정 안 됨: %v", err)
	} else {
		origins := []string{"http://localhost:8080"}
		if app := env("FLY_APP_NAME"); app != "" {
			origins = append(origins, "https://"+app+".fly.dev")
		}
		for _, o := range strings.Split(env("EXTRA_ORIGINS"), ",") { // 도메인 연결하면 여기에
			if o = strings.TrimSpace(o); o != "" {
				origins = append(origins, o)
			}
		}
		if err := files.setCORS(ctx, origins); err != nil {
			log.Printf("버킷 CORS 설정 실패 (브라우저 직접 업로드 안 될 수 있음): %v", err)
		}
	}

	api := &API{db: db, files: files, secret: tokenSecret(env("TOKEN_SECRET"))}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("/readyz", api.ready)
	mux.HandleFunc("/api/public/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"build": env("BUILD_TAG"), "app": env("FLY_APP_NAME"), "dev": devTools()}) // Actions 가 넣는 빌드 번호·시각
	})
	mux.HandleFunc("/files/", api.fileLink) // 만료 없는 고정 파일 주소
	mux.Handle("/api/", api)
	mux.Handle("/", staticHandler(root))

	port := env("PORT")
	if port == "" {
		port = "8080"
	}
	srv := &http.Server{Addr: ":" + port, Handler: secure(mux), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("서버: http://localhost:%s", port)
	log.Fatal(srv.ListenAndServe())
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		h.ServeHTTP(w, r)
	})
}

// 화면 파일. 폴더 목록은 보여주지 않고, /login 처럼 확장자 없이 와도 login.html 을 찾아 줌
func staticHandler(root string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		p := filepath.Join(root, filepath.FromSlash(filepath.Clean("/"+r.URL.Path)))
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			p = filepath.Join(p, "index.html")
		} else if err != nil && filepath.Ext(p) == "" {
			p += ".html"
		}
		f, err := os.Open(p)
		if err != nil {
			http.Error(w, "페이지를 찾을 수 없습니다.", 404)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.Error(w, "페이지를 찾을 수 없습니다.", 404)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	})
}
