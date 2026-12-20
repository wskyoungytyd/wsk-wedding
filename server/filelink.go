package main

// 고정 파일 주소: /files/<객체 키>  (?dl=1 이면 내려받기)
// 만료 없는 간단한 주소. 서버가 DB에 등록된 장면 파일인지 확인한 뒤,
// 그때마다 짧은 서명 URL을 새로 만들어 Tigris 로 넘겨 줍니다(버킷은 계속 비공개).
// 얼굴 사진(app_accounts.photo_key)은 여기서 열지 않습니다.

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5"
)

func (a *API) fileLink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(405)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/files/")
	if a.files == nil || key == "" || strings.Contains(key, "..") {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	var ok bool
	err := a.db.pool.QueryRow(ctx, `select exists(select 1 from wedding_scenes where media_key = $1)
		or exists(select 1 from hall_scenes where sample_media_key = $1)`, key).Scan(&ok)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		log.Printf("file link: %v", err)
		http.Error(w, "잠시 후 다시 시도하세요", 503)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	in := &s3.GetObjectInput{Bucket: aws.String(a.files.bucket), Key: aws.String(key)}
	if r.URL.Query().Get("dl") != "" {
		in.ResponseContentDisposition = aws.String(`attachment; filename="` + key[strings.LastIndex(key, "/")+1:] + `"`)
	}
	p, err := a.files.presign.PresignGetObject(ctx, in, s3.WithPresignExpires(10*time.Minute))
	if err != nil {
		log.Printf("file link presign: %v", err)
		http.Error(w, "파일 주소를 만들지 못했습니다", 500)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, p.URL, http.StatusFound)
}
