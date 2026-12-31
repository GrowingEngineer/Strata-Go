package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// ObjectInfo 是对象存储侧的最小元数据。 | ObjectInfo is the minimal metadata on the object storage side.
type ObjectInfo struct {
	Size        int64
	ContentType string
}

// Storage 抽象对象存储能力，便于替换实现与单测打桩。 | Storage abstracts object storage capabilities for easier implementation replacement and unit testing.
type Storage interface {
	// EnsureBuckets 校验 bucket 是否存在，不存在则创建（已存在不报错）。 | EnsureBuckets checks whether a bucket exists, creates it if not (no error if already exists).
	EnsureBuckets(ctx context.Context, buckets ...string) error
	// PutObject 上传对象。 | PutObject uploads the object.
	PutObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string) error
	// StatObject 读取对象元数据。 | StatObject reads the metadata of an object.
	StatObject(ctx context.Context, bucket, key string) (*ObjectInfo, error)
	// GetObject 返回对象读取流与元数据。 | GetObject returns the object read stream and metadata.
	GetObject(ctx context.Context, bucket, key string) (io.ReadCloser, *ObjectInfo, error)
	// PresignGet 生成下载用预签名地址。 | PresignGet generates a pre-signed URL for download.
	PresignGet(ctx context.Context, bucket, key string, expiry time.Duration) (string, error)
	// PresignPut 生成直传用预签名地址与建议请求头。 | PresignPut generates a direct transmission pre-signature address with a suggested request header.
	PresignPut(ctx context.Context, bucket, key string, expiry time.Duration, contentType string) (string, http.Header, error)
	// RemoveObject 删除对象；对象不存在时返回 nil，保证回收任务可重复执行。 | RemoveObject deletes an object; returns nil if the object does not exist, ensuring that the cleanup task can be executed repeatedly.
	RemoveObject(ctx context.Context, bucket, key string) error
}

// MinIOStorage 是基于 minio-go v7 的对象存储实现。 | MinIOStorage is an object storage implementation based on minio-go v7.
type MinIOStorage struct {
	client *minio.Client
}

// NewMinIOStorage 创建 MinIO 客户端，endpoint 形如 127.0.0.1:9005。 | NewMinIOStorage creates a MinIO client with endpoint like 127.0.0.1:9005.
func NewMinIOStorage(endpoint, accessKey, secretKey string, secure bool) (*MinIOStorage, error) {
	if endpoint == "" || accessKey == "" || secretKey == "" {
		return nil, errors.New("file: MINIO_ENDPOINT / MINIO_ACCESS_KEY / MINIO_SECRET_KEY 不能为空")
	}
	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: secure,
	})
	if err != nil {
		return nil, fmt.Errorf("file: 初始化 MinIO 客户端失败: %w", err)
	}
	return &MinIOStorage{client: client}, nil
}

// EnsureBuckets 逐个校验并创建 bucket，已存在则跳过。 | EnsureBuckets validate and create buckets one by one; if they already exist, they are skipped.
func (s *MinIOStorage) EnsureBuckets(ctx context.Context, buckets ...string) error {
	for _, bucket := range buckets {
		if bucket == "" {
			continue
		}
		exists, err := s.client.BucketExists(ctx, bucket)
		if err != nil {
			if !isBucketMissing(err) {
				return fmt.Errorf("file: 校验 bucket %s 失败: %w", bucket, err)
			}
			exists = false
		}
		if exists {
			continue
		}
		if err := s.client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			if isBucketOwned(err) {
				continue
			}
			return fmt.Errorf("file: 创建 bucket %s 失败: %w", bucket, err)
		}
	}
	return nil
}

// PutObject 上传对象。 | PutObject uploads the object.
func (s *MinIOStorage) PutObject(ctx context.Context, bucket, key string, r io.Reader, size int64, contentType string) error {
	_, err := s.client.PutObject(ctx, bucket, key, r, size, minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("file: 上传对象 %s 失败: %w", key, err)
	}
	return nil
}

// StatObject 读取对象元数据。 | StatObject reads the metadata of an object.
// 对象不存在时返回被 errObjectNotFound 包装的错误，便于上层区分「对象缺失」与「存储故障」。 | When the object does not exist, it returns an error wrapped by errObjectNotFound, making it easier for the upper layer to distinguish between 'object missing' and 'storage failure'.
func (s *MinIOStorage) StatObject(ctx context.Context, bucket, key string) (*ObjectInfo, error) {
	info, err := s.client.StatObject(ctx, bucket, key, minio.StatObjectOptions{})
	if err != nil {
		if isObjectMissing(err) {
			return nil, fmt.Errorf("file: 对象 %s 不存在: %w", key, errObjectNotFound)
		}
		return nil, fmt.Errorf("file: 读取对象元数据 %s 失败: %w", key, err)
	}
	return &ObjectInfo{Size: info.Size, ContentType: info.ContentType}, nil
}

// GetObject 打开对象读取流。 | GetObject opens the object read stream.
func (s *MinIOStorage) GetObject(ctx context.Context, bucket, key string) (io.ReadCloser, *ObjectInfo, error) {
	obj, err := s.client.GetObject(ctx, bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("file: 打开对象 %s 失败: %w", key, err)
	}
	info, err := obj.Stat()
	if err != nil {
		_ = obj.Close()
		return nil, nil, fmt.Errorf("file: 读取对象 %s 元数据失败: %w", key, err)
	}
	return obj, &ObjectInfo{Size: info.Size, ContentType: info.ContentType}, nil
}

// PresignGet 生成下载预签名地址。 | PresignGet generates pre-signed URL for download.
func (s *MinIOStorage) PresignGet(ctx context.Context, bucket, key string, expiry time.Duration) (string, error) {
	u, err := s.client.PresignedGetObject(ctx, bucket, key, expiry, url.Values{})
	if err != nil {
		return "", fmt.Errorf("file: 生成下载地址失败: %w", err)
	}
	return u.String(), nil
}

// PresignPut 生成直传预签名地址，并给出前端需要携带的请求头。 | PresignPut generates a direct presignature address and provides the request header that the frontend needs to carry.
func (s *MinIOStorage) PresignPut(ctx context.Context, bucket, key string, expiry time.Duration, contentType string) (string, http.Header, error) {
	u, err := s.client.PresignedPutObject(ctx, bucket, key, expiry)
	if err != nil {
		return "", nil, fmt.Errorf("file: 生成直传地址失败: %w", err)
	}
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return u.String(), header, nil
}

// RemoveObject 删除对象。 | RemoveObject Delete object.
// 对象本就不存在时视为删除成功（回收任务可能重复执行），返回 nil。 | If the object does not exist, it is considered successfully deleted (recovery tasks may be executed repeatedly), returning nil.
func (s *MinIOStorage) RemoveObject(ctx context.Context, bucket, key string) error {
	err := s.client.RemoveObject(ctx, bucket, key, minio.RemoveObjectOptions{})
	if err == nil {
		return nil
	}
	if isObjectMissing(err) {
		return nil
	}
	return fmt.Errorf("file: 删除对象 %s 失败: %w", key, err)
}

// isObjectMissing 判断错误是否为对象不存在。 | isObjectMissing determines whether an error is due to an object not existing.
func isObjectMissing(err error) bool {
	if err == nil {
		return false
	}
	resp := minio.ToErrorResponse(err)
	if resp.Code == "NoSuchKey" || resp.Code == "NoSuchObject" || resp.Code == "NotFound" {
		return true
	}
	return errors.Is(err, errObjectNotFound)
}

// errObjectNotFound 是对象不存在的内部哨兵错误，便于测试与上层判断。 | errObjectNotFound is an internal sentinel error that does not exist on the object, making it easier for testing and higher-level judgment.
var errObjectNotFound = errors.New("file: 对象不存在")

// isBucketMissing 判断错误是否为 bucket 不存在。 | isBucketMissing determines whether the error is due to the bucket not existing.
func isBucketMissing(err error) bool {
	resp := minio.ToErrorResponse(err)
	return resp.Code == "NoSuchBucket" || resp.Code == "NoSuchBucketPolicy"
}

// isBucketOwned 判断错误是否为「bucket 已归当前账号所有」。 | isBucketOwned determines whether the error indicates the bucket is already owned by the current account.
func isBucketOwned(err error) bool {
	resp := minio.ToErrorResponse(err)
	return resp.Code == "BucketAlreadyOwnedByYou" || resp.Code == "BucketAlreadyExists"
}
