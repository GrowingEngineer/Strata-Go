package service

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"strata/app/file/internal/file/model"
	"strata/app/file/internal/file/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
	"strata/pkg/idgen"
)

// UploadInput 是单个上传文件的入参。 | UploadInput is the input parameter for uploading a single file.
type UploadInput struct {
	FileName    string
	ContentType string
	Size        int64
	Reader      io.Reader
	BizType     string
	BizID       string
}

// UploadResult 是单个文件的上传结果，Dedup 表示命中内容去重复用。 | UploadResult is the upload result of a single file, Dedup indicates content deduplication.
type UploadResult struct {
	File  *model.File `json:"file"`
	Dedup bool        `json:"dedup"`
}

// FileDetail 是文件元数据 + 预签名下载地址。 | FileDetail is file metadata + pre-signed download URL.
type FileDetail struct {
	File        *model.File `json:"file"`
	DownloadURL string      `json:"download_url"`
	ExpireAt    time.Time   `json:"expire_at"`
}

// PresignRequest 是直传地址申请入参。 | PresignRequest is a direct address request for entry.
type PresignRequest struct {
	FileName      string `json:"file_name"`
	ContentType   string `json:"content_type"`
	BizType       string `json:"biz_type"`
	BizID         string `json:"biz_id"`
	ExpireSeconds int    `json:"expire_seconds"`
}

// PresignResult 是直传地址申请结果。 | PresignResult is the result of the direct upload address application.
type PresignResult struct {
	FileID    int64             `json:"file_id"`
	ObjectKey string            `json:"object_key"`
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpireAt  time.Time         `json:"expire_at"`
	Bucket    string            `json:"bucket"`
}

// Upload 批量上传文件：逐个做文件名清洗、类型校验、大小校验、sha256 去重与对象落盘。 | Upload batch uploads files: individually perform filename cleaning, type check, size check, sha256 deduplication, and object storage.
func (s *Service) Upload(ctx context.Context, claims *authx.Claims, inputs []*UploadInput) ([]*UploadResult, error) {
	if claims == nil || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing valid tenant context")
	}
	if len(inputs) == 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "no files received")
	}
	results := make([]*UploadResult, 0, len(inputs))
	for idx, in := range inputs {
		if in == nil || in.Reader == nil {
			return nil, errcode.Newf(errcode.CodeInvalidArgument, "file %d is missing content", idx+1)
		}
		res, err := s.uploadOne(ctx, claims, in)
		if err != nil {
			if e, ok := err.(*errcode.Error); ok {
				return nil, errcode.Newf(e.Code(), "file %d (%s): %s", idx+1, in.FileName, errcode.Localize(e, i18n.FromContext(ctx)))
			}
			return nil, err
		}
		results = append(results, res)
	}
	return results, nil
}

// uploadOne 处理单个文件上传。 | uploadOne handles single file upload.
func (s *Service) uploadOne(ctx context.Context, claims *authx.Claims, in *UploadInput) (*UploadResult, error) {
	safeName, err := SanitizeFileName(in.FileName)
	if err != nil {
		return nil, err
	}
	contentType, err := ValidateFileType(safeName, in.ContentType)
	if err != nil {
		return nil, err
	}
	if in.Size > MaxFileSize {
		return nil, errcode.Newf(errcode.CodeResourceExhausted, "file %s exceeds the 100MB single-file limit", safeName)
	}

	tmp, err := os.CreateTemp("", "strata-upload-*")
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to create temporary file").WithCause(err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()

	sha := sha256.New()
	md5h := md5.New()
	size, err := io.Copy(io.MultiWriter(tmp, sha, md5h), io.LimitReader(in.Reader, MaxFileSize+1))
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to read upload content").WithCause(err)
	}
	if size == 0 {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "file %s is empty", safeName)
	}
	if size > MaxFileSize {
		return nil, errcode.Newf(errcode.CodeResourceExhausted, "file %s exceeds the 100MB single-file limit", safeName)
	}
	sum := hex.EncodeToString(sha.Sum(nil))
	sumMD5 := hex.EncodeToString(md5h.Sum(nil))

	// 内容去重：同租户同 sha256 且未删除时直接复用已有记录，不再重复落对象。 | Content deduplication: If the tenant uses the same SHA256 and the record is not deleted, the existing record is directly reused without duplicate entries.
	existing, findErr := s.repo.FindBySHA256(ctx, claims.CompanyID, sum)
	if findErr == nil && existing != nil {
		return &UploadResult{File: existing, Dedup: true}, nil
	}
	if findErr != nil && !errors.Is(findErr, repo.ErrNotFound) {
		return nil, errcode.New(errcode.CodeInternal, "failed to query deduplication records").WithCause(findErr)
	}

	fileID, err := idgen.NextID()
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to generate file ID").WithCause(err)
	}
	objectKey := s.objectKey(fileID, safeName)

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to locate temporary file").WithCause(err)
	}
	if err := s.store.PutObject(ctx, s.bucket, objectKey, tmp, size, contentType); err != nil {
		return nil, errcode.New(errcode.CodeUnavailable, "failed to write to object storage").WithCause(err)
	}

	f := &model.File{
		ID:           fileID,
		TenantID:     claims.CompanyID,
		FileName:     safeName,
		ObjectKey:    objectKey,
		FileSize:     size,
		ContentType:  contentType,
		MD5:          sumMD5,
		SHA256:       sum,
		BizType:      strings.TrimSpace(in.BizType),
		BizID:        strings.TrimSpace(in.BizID),
		CreatedBy:    claims.UserID,
		UploadStatus: model.UploadStatusDone,
		CreateTime:   s.now(),
	}
	if err := s.repo.Create(ctx, f); err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to write file record").WithCause(err)
	}
	return &UploadResult{File: f, Dedup: false}, nil
}

// Get 返回文件元数据与默认 15 分钟的预签名下载地址。 | Get returns file metadata along with a default 15-minute pre-signed download URL.
func (s *Service) Get(ctx context.Context, claims *authx.Claims, id int64) (*FileDetail, error) {
	f, err := s.mustGet(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	downloadURL, err := s.store.PresignGet(ctx, s.bucket, f.ObjectKey, s.presignTTL)
	if err != nil {
		return nil, errcode.New(errcode.CodeUnavailable, "failed to generate presigned download URL").WithCause(err)
	}
	return &FileDetail{File: f, DownloadURL: downloadURL, ExpireAt: s.now().Add(s.presignTTL)}, nil
}

// Download 打开文件对象读取流，供 HTTP 层流式回写。 | Download opens the file object read stream for streaming back at the HTTP layer.
func (s *Service) Download(ctx context.Context, claims *authx.Claims, id int64) (*model.File, io.ReadCloser, *ObjectInfo, error) {
	f, err := s.mustGet(ctx, claims, id)
	if err != nil {
		return nil, nil, nil, err
	}
	reader, info, err := s.store.GetObject(ctx, s.bucket, f.ObjectKey)
	if err != nil {
		return nil, nil, nil, errcode.New(errcode.CodeUnavailable, "failed to read file object").WithCause(err)
	}
	return f, reader, info, nil
}

// Delete 逻辑删除文件记录，不删除 MinIO 对象（保留审计与恢复能力）。 | Delete logically deletes file records without deleting MinIO objects (retaining audit and recovery capabilities).
func (s *Service) Delete(ctx context.Context, claims *authx.Claims, id int64) error {
	if claims == nil || claims.CompanyID <= 0 {
		return errcode.New(errcode.CodeUnauthenticated, "missing valid tenant context")
	}
	if id <= 0 {
		return errcode.New(errcode.CodeInvalidArgument, "invalid file ID")
	}
	err := s.repo.SoftDelete(ctx, claims.CompanyID, id)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return errcode.New(errcode.CodeNotFound, "file does not exist or has been deleted")
		}
		return errcode.New(errcode.CodeInternal, "failed to delete file record").WithCause(err)
	}
	return nil
}

// ConfirmUpload 确认前端直传完成：以对象存储实际大小为准回填并置为已完成。 | ConfirmUpload confirms frontend passthrough completed: backfill and unposition are considered complete based on the actual size of the object stored.
func (s *Service) ConfirmUpload(ctx context.Context, claims *authx.Claims, id int64) (*model.File, error) {
	if claims == nil || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing valid tenant context")
	}
	if id <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid file ID")
	}
	f, err := s.mustGet(ctx, claims, id)
	if err != nil {
		return nil, err
	}
	info, err := s.store.StatObject(ctx, s.bucket, f.ObjectKey)
	if err != nil {
		return nil, errcode.New(errcode.CodeNotFound, "object has not finished uploading").WithCause(err)
	}
	contentType := f.ContentType
	if info != nil && strings.TrimSpace(info.ContentType) != "" {
		contentType = info.ContentType
	}
	var size int64
	if info != nil {
		size = info.Size
	}
	if err := s.repo.ConfirmUpload(ctx, claims.CompanyID, id, size, contentType); err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to confirm direct upload").WithCause(err)
	}
	return s.mustGet(ctx, claims, id)
}

// List 分页查询文件，支持 biz_type / biz_id / 文件名模糊过滤。 | List paginated query files, supporting fuzzy filtering by biz_type / biz_id / file name.
func (s *Service) List(ctx context.Context, claims *authx.Claims, filter repo.Filter, page dbx.PageReq) (dbx.PageResp[*model.File], error) {
	if claims == nil || claims.CompanyID <= 0 {
		return dbx.PageResp[*model.File]{}, errcode.New(errcode.CodeUnauthenticated, "missing valid tenant context")
	}
	list, total, err := s.repo.List(ctx, claims.CompanyID, filter, page)
	if err != nil {
		return dbx.PageResp[*model.File]{}, errcode.New(errcode.CodeInternal, "failed to query file list").WithCause(err)
	}
	return dbx.NewPageResp(list, total, page), nil
}

// PresignUpload 申请前端直传的预签名 PUT 地址，并落一条待完成记录。 | PresignUpload applies for a pre-signed PUT address for frontend direct upload and records a pending completion entry.
// 未完成的记录由回收任务（service.Reaper，默认每 24 小时）扫描并回收： | Incomplete records are scanned and recovered by the reaper task (service.Reaper, default every 24 hours):
// 删除对应对象后把记录标记为 upload_status=2、deleted=1。 | After deleting the corresponding object, mark the record as upload_status=2 and deleted=1.
func (s *Service) PresignUpload(ctx context.Context, claims *authx.Claims, req *PresignRequest) (*PresignResult, error) {
	if claims == nil || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing valid tenant context")
	}
	if req == nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, "request body cannot be empty")
	}
	safeName, err := SanitizeFileName(req.FileName)
	if err != nil {
		return nil, err
	}
	contentType, err := ValidateFileType(safeName, req.ContentType)
	if err != nil {
		return nil, err
	}
	expiry := s.presignTTL
	if req.ExpireSeconds > 0 {
		expiry = time.Duration(req.ExpireSeconds) * time.Second
		if expiry < time.Minute {
			expiry = time.Minute
		}
		if expiry > 24*time.Hour {
			expiry = 24 * time.Hour
		}
	}

	fileID, err := idgen.NextID()
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to generate file ID").WithCause(err)
	}
	objectKey := s.objectKey(fileID, safeName)
	url, headers, err := s.store.PresignPut(ctx, s.bucket, objectKey, expiry, contentType)
	if err != nil {
		return nil, errcode.New(errcode.CodeUnavailable, "failed to generate direct upload URL").WithCause(err)
	}

	f := &model.File{
		ID:           fileID,
		TenantID:     claims.CompanyID,
		FileName:     safeName,
		ObjectKey:    objectKey,
		FileSize:     0,
		ContentType:  contentType,
		BizType:      strings.TrimSpace(req.BizType),
		BizID:        strings.TrimSpace(req.BizID),
		CreatedBy:    claims.UserID,
		UploadStatus: model.UploadStatusPending,
		CreateTime:   s.now(),
	}
	if err := s.repo.Create(ctx, f); err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to write direct upload record").WithCause(err)
	}

	hdr := make(map[string]string, len(headers))
	for k := range headers {
		hdr[k] = headers.Get(k)
	}
	return &PresignResult{
		FileID:    fileID,
		ObjectKey: objectKey,
		URL:       url,
		Method:    http.MethodPut,
		Headers:   hdr,
		ExpireAt:  s.now().Add(expiry),
		Bucket:    s.bucket,
	}, nil
}

// StalePendingUploads 查询当前租户超过 24 小时仍未完成的直传记录，用于巡检确认回收影响面。 | StalePendingUploads queries the direct upload records of the current tenant that have not been completed for more than 24 hours, used for inspection to confirm the impact of reclamation.
func (s *Service) StalePendingUploads(ctx context.Context, claims *authx.Claims) ([]*model.File, error) {
	if claims == nil || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing valid tenant context")
	}
	list, err := s.repo.ListStalePending(ctx, claims.CompanyID, s.now().Add(-PendingUploadTTL), 200)
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to query unfinished direct upload records").WithCause(err)
	}
	return list, nil
}

// mustGet 读取未删除文件记录，统一错误映射。 | mustGet reads undeleted file records with unified error mapping.
func (s *Service) mustGet(ctx context.Context, claims *authx.Claims, id int64) (*model.File, error) {
	if claims == nil || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing valid tenant context")
	}
	if id <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid file ID")
	}
	f, err := s.repo.GetByID(ctx, claims.CompanyID, id)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "file does not exist or has been deleted")
		}
		return nil, errcode.New(errcode.CodeInternal, "failed to read file record").WithCause(err)
	}
	return f, nil
}

// objectKey 生成对象 key：yyyy/MM/dd/<file_id>-<安全文件名>。 | objectKey generates object key: yyyy/MM/dd/<file_id>-<safe_file_name>.
func (s *Service) objectKey(fileID int64, safeName string) string {
	return fmt.Sprintf("%s/%d-%s", s.now().Format("2006/01/02"), fileID, safeName)
}
