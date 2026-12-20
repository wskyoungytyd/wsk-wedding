package main

// 사용자 얼굴 사진: 화면에서 1024px JPEG 로 줄여 서버로 보내면, 서버가 Tigris(비공개)에 넣고
// app_accounts.photo_key 에 키만 저장합니다. 보여줄 때는 1시간짜리 서명 URL.
//   GET    /api/me          내 정보 + photoUrl
//   POST   /api/me/photo    사진 올리기 (본문 = 이미지 바이트, 최대 5MB, jpeg/png/webp)
//   DELETE /api/me/photo    사진 지우기

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5"
)

const maxPhoto = 5 << 20

func (f *Files) put(ctx context.Context, key, mime string, b []byte) error {
	_, err := f.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(f.bucket), Key: aws.String(key), ContentType: aws.String(mime), Body: bytes.NewReader(b),
	})
	return err
}

func (f *Files) remove(ctx context.Context, key string) error {
	_, err := f.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(f.bucket), Key: aws.String(key)})
	return err
}

func (d *DB) photoKey(ctx context.Context, acc string) (string, error) {
	var k string
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "select coalesce(photo_key,'') from app_accounts where account_id = auth.uid()").Scan(&k)
	})
	return k, err
}

// 새 키 저장, 예전 키를 돌려줌
func (d *DB) setPhotoKey(ctx context.Context, acc, key string) (string, error) {
	var old string
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "select coalesce(photo_key,'') from app_accounts where account_id = auth.uid()").Scan(&old); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "update app_accounts set photo_key = $1, photo_updated_at = now() where account_id = auth.uid()", nz(key))
		return err
	})
	return old, err
}

func (a *API) me(w http.ResponseWriter, r *http.Request, acc Account) {
	ctx := r.Context()
	out := map[string]any{"accountId": acc.ID, "accountType": acc.Type, "name": acc.Name, "photoUrl": ""}
	k, err := a.db.photoKey(ctx, acc.ID)
	if err != nil {
		dbError(w, "내 정보 조회", err)
		return
	}
	if k != "" && a.files != nil {
		if u, err := a.files.downloadURL(ctx, k); err == nil {
			out["photoUrl"] = u
		}
	}
	writeJSON(w, 200, out)
}

func (a *API) photo(w http.ResponseWriter, r *http.Request, acc Account) {
	if a.files == nil {
		fail(w, 503, "파일 저장소가 설정되지 않았습니다")
		return
	}
	ctx := r.Context()
	switch r.Method {
	case "POST":
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPhoto))
		if err != nil {
			fail(w, 413, "사진은 5MB 이하만 올릴 수 있습니다")
			return
		}
		mime := http.DetectContentType(b) // 파일 내용으로 판별 (이름·헤더는 믿지 않음)
		ext := map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}[mime]
		if ext == "" {
			fail(w, 400, "JPG, PNG, WEBP 사진만 올릴 수 있습니다")
			return
		}
		key := fmt.Sprintf("accounts/%s/face-%d.%s", acc.ID, time.Now().UnixMilli(), ext)
		if err := a.files.put(ctx, key, mime, b); err != nil {
			log.Printf("photo put: %v", err)
			fail(w, 500, "사진을 저장하지 못했습니다")
			return
		}
		old, err := a.db.setPhotoKey(ctx, acc.ID, key)
		if err != nil {
			a.files.remove(context.Background(), key)
			dbError(w, "사진 저장", err)
			return
		}
		if old != "" {
			a.files.remove(context.Background(), old)
		}
		u, _ := a.files.downloadURL(ctx, key)
		writeJSON(w, 200, map[string]string{"photoUrl": u})
	case "DELETE":
		old, err := a.db.setPhotoKey(ctx, acc.ID, "")
		if err != nil {
			dbError(w, "사진 삭제", err)
			return
		}
		if old != "" {
			a.files.remove(context.Background(), old)
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		fail(w, 405, "지원하지 않는 요청")
	}
}
