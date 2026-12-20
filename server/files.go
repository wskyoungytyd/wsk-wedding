package main

// 파일 저장소: Fly Tigris (S3 호환). `fly storage create` 가 넣어 주는
// AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY / AWS_ENDPOINT_URL_S3 / AWS_REGION / BUCKET_NAME 을 사용.
// 큰 사진·영상은 서버를 거치지 않고, 서버가 발급한 서명 URL로 브라우저가 Tigris에 직접 올립니다.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type Files struct {
	bucket  string
	client  *s3.Client
	presign *s3.PresignClient
}

func openFiles(ctx context.Context) (*Files, error) {
	bucket := env("BUCKET_NAME")
	if bucket == "" || env("AWS_ACCESS_KEY_ID") == "" {
		return nil, errors.New("BUCKET_NAME / AWS_ACCESS_KEY_ID 없음")
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.Region == "" {
		cfg.Region = "auto"
	}
	ep := env("AWS_ENDPOINT_URL_S3")
	if ep == "" {
		ep = "https://t3.storage.dev"
	}
	c := s3.NewFromConfig(cfg, func(o *s3.Options) { o.BaseEndpoint = aws.String(ep) })
	return &Files{bucket: bucket, client: c, presign: s3.NewPresignClient(c)}, nil
}

func (f *Files) check(ctx context.Context) error {
	_, err := f.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(f.bucket)})
	return err
}

func (f *Files) uploadURL(ctx context.Context, key, mime string) (string, error) {
	r, err := f.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(f.bucket), Key: aws.String(key), ContentType: aws.String(mime),
	}, s3.WithPresignExpires(15*time.Minute))
	if err != nil {
		return "", err
	}
	return r.URL, nil
}

const urlTTL = time.Hour

// 다운로드용 (브라우저가 열지 않고 파일로 저장하게)
func (f *Files) attachmentURL(ctx context.Context, key string) (string, error) {
	name := key[strings.LastIndex(key, "/")+1:]
	r, err := f.presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(f.bucket), Key: aws.String(key),
		ResponseContentDisposition: aws.String(`attachment; filename="` + name + `"`)}, s3.WithPresignExpires(urlTTL))
	if err != nil {
		return "", err
	}
	return r.URL, nil
}

func (f *Files) downloadURL(ctx context.Context, key string) (string, error) {
	r, err := f.presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(f.bucket), Key: aws.String(key)},
		s3.WithPresignExpires(time.Hour))
	if err != nil {
		return "", err
	}
	return r.URL, nil
}
