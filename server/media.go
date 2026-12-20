package main

// 장면 파일 올리기 (큰 동영상도 되도록 브라우저 → Tigris 직접 업로드)
//   1) POST /api/media/upload-url {target, id, fileName, mime, size}  → {key, url}  (권한·사진/동영상 종류·크기 확인)
//   2) 브라우저가 url 로 PUT (Content-Type = mime)
//   3) POST /api/media/confirm {target, id, key, seconds?}  → 실제 올라간 파일 확인 후 DB에 키 저장, 예전 파일 삭제
// target: hall_scene (홀 기본 장면 샘플, 예식장 관리자·슈퍼 관리자) | wedding_scene (예식 장면, 신랑·신부·편집자)

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/jackc/pgx/v5"
)

const (
	maxPhotoBytes = 30 << 20 // 30MB
	maxVideoBytes = 2 << 30  // 2GB
)

// 브라우저에서 직접 올릴 수 있게 버킷 CORS 설정 (시작할 때 한 번)
func (f *Files) setCORS(ctx context.Context, origins []string) error {
	_, err := f.client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket: aws.String(f.bucket),
		CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{{
			AllowedOrigins: origins,
			AllowedMethods: []string{"PUT", "GET", "HEAD"},
			AllowedHeaders: []string{"*"},
			ExposeHeaders:  []string{"ETag"},
			MaxAgeSeconds:  aws.Int32(3600),
		}}},
	})
	return err
}

func (f *Files) head(ctx context.Context, key string) (size int64, mime string, err error) {
	o, err := f.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(f.bucket), Key: aws.String(key)})
	if err != nil {
		return 0, "", err
	}
	return aws.ToInt64(o.ContentLength), aws.ToString(o.ContentType), nil
}

type mediaTarget struct {
	MediaType string // photo | video
	Prefix    string // 키 앞부분
	OldKey    string
	MaxSec    *int
}

// 대상 확인: 권한이 없거나 없는 대상이면 nil
func (d *DB) mediaTarget(ctx context.Context, acc, target, id string) (*mediaTarget, error) {
	var t mediaTarget
	var ok bool
	err := d.asUser(ctx, acc, func(tx pgx.Tx) error {
		switch target {
		case "hall_scene":
			return tx.QueryRow(ctx, `select media_type, 'halls/'||hall_id||'/scenes/'||hall_scene_id||'/', coalesce(sample_media_key,''),
				max_media_seconds, is_hall_admin(hall_id) or is_super_admin() from hall_scenes where hall_scene_id = $1`, id).
				Scan(&t.MediaType, &t.Prefix, &t.OldKey, &t.MaxSec, &ok)
		case "wedding_scene":
			return tx.QueryRow(ctx, `select ws.media_type, 'weddings/'||ws.wedding_id||'/scenes/'||ws.wedding_scene_id||'/', coalesce(ws.media_key,''),
				hs.max_media_seconds, is_wedding_member(ws.wedding_id, array['owner','groom','bride','editor'])
				from wedding_scenes ws left join hall_scenes hs on hs.hall_scene_id = ws.hall_scene_id
				where ws.wedding_scene_id = $1`, id).Scan(&t.MediaType, &t.Prefix, &t.OldKey, &t.MaxSec, &ok)
		}
		return pgx.ErrNoRows
	})
	if err == pgx.ErrNoRows || (err == nil && !ok) {
		return nil, nil
	}
	return &t, err
}

func mimeFits(mediaType, mime string) bool {
	if mediaType == "video" {
		return strings.HasPrefix(mime, "video/")
	}
	return strings.HasPrefix(mime, "image/")
}

func (a *API) media(w http.ResponseWriter, r *http.Request, acc Account) {
	if a.files == nil {
		fail(w, 503, "파일 저장소가 설정되지 않았습니다")
		return
	}
	ctx := r.Context()
	var in struct {
		Target, ID, FileName, Mime, Key string
		Size                            int64
		Seconds                         *float64
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil || in.ID == "" {
		fail(w, 400, "잘못된 요청")
		return
	}
	t, err := a.db.mediaTarget(ctx, acc.ID, in.Target, in.ID)
	if err != nil {
		dbError(w, "권한 확인", err)
		return
	}
	if t == nil {
		fail(w, 403, "이 장면에 파일을 올릴 권한이 없습니다")
		return
	}
	kind := map[string]string{"photo": "사진", "video": "동영상"}[t.MediaType]
	limit := int64(maxPhotoBytes)
	if t.MediaType == "video" {
		limit = maxVideoBytes
	}

	switch r.URL.Path {
	case "/api/media/upload-url":
		if !mimeFits(t.MediaType, in.Mime) {
			fail(w, 400, "이 장면은 "+kind+"만 올릴 수 있습니다")
			return
		}
		if in.Size > limit {
			fail(w, 413, fmt.Sprintf("%s은(는) %dMB 이하만 올릴 수 있습니다", kind, limit>>20))
			return
		}
		if t.MaxSec != nil && in.Seconds != nil && *in.Seconds > float64(*t.MaxSec) {
			fail(w, 400, fmt.Sprintf("동영상은 최대 %d초까지 올릴 수 있습니다", *t.MaxSec))
			return
		}
		name := safeName.ReplaceAllString(path.Base(in.FileName), "_")
		if len(name) > 80 {
			name = name[len(name)-80:]
		}
		key := fmt.Sprintf("%s%d-%s", t.Prefix, time.Now().UnixMilli(), name)
		u, err := a.files.uploadURL(ctx, key, in.Mime)
		if err != nil {
			log.Printf("presign: %v", err)
			fail(w, 500, "업로드 주소를 만들지 못했습니다")
			return
		}
		writeJSON(w, 200, map[string]string{"key": key, "url": u})

	case "/api/media/confirm":
		if !strings.HasPrefix(in.Key, t.Prefix) || strings.Contains(in.Key, "..") {
			fail(w, 400, "잘못된 파일 키")
			return
		}
		size, mime, err := a.files.head(ctx, in.Key)
		if err != nil {
			fail(w, 400, "올라간 파일을 찾을 수 없습니다. 다시 올려 주세요")
			return
		}
		if size > limit || !mimeFits(t.MediaType, mime) {
			a.files.remove(context.Background(), in.Key)
			fail(w, 400, "파일 종류나 크기가 맞지 않아 지웠습니다")
			return
		}
		var n int64
		if in.Target == "hall_scene" {
			n, err = a.db.execAs(ctx, acc.ID, "update hall_scenes set sample_media_key = $1 where hall_scene_id = $2", in.Key, in.ID)
		} else {
			n, err = a.db.execAs(ctx, acc.ID, `update wedding_scenes set media_key = $1, media_mime = $2, media_bytes = $3, media_seconds = $4
				where wedding_scene_id = $5`, in.Key, mime, size, in.Seconds, in.ID)
		}
		if err != nil || n == 0 {
			a.files.remove(context.Background(), in.Key)
			if err != nil {
				dbError(w, "파일 저장", err)
			} else {
				fail(w, 403, "저장 권한이 없습니다")
			}
			return
		}
		if t.OldKey != "" && t.OldKey != in.Key {
			a.files.remove(context.Background(), t.OldKey)
		}
		u, _ := a.files.downloadURL(ctx, in.Key)
		writeJSON(w, 200, map[string]any{"key": in.Key, "url": u, "bytes": size, "mime": mime})

	case "/api/media/remove":
		var n int64
		if in.Target == "hall_scene" {
			n, err = a.db.execAs(ctx, acc.ID, "update hall_scenes set sample_media_key = null where hall_scene_id = $1", in.ID)
		} else {
			n, err = a.db.execAs(ctx, acc.ID, `update wedding_scenes set media_key = null, media_mime = null, media_bytes = null,
				media_seconds = null where wedding_scene_id = $1`, in.ID)
		}
		if err != nil {
			dbError(w, "파일 삭제", err)
			return
		}
		if n > 0 && t.OldKey != "" {
			a.files.remove(context.Background(), t.OldKey)
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		fail(w, 404, "없는 API")
	}
}
