// Package model 定义文件服务的持久化数据结构，对应 platform_file.sys_file。 | The package model defines the persistent data structure for the file service, corresponding to platform_file.sys_file.
package model

import "time"

// 上传状态取值，供直传场景区分「已下发地址但未确认」与「对象已就位」。 | Upload status values, used in direct upload scenarios to distinguish between 'address issued but not confirmed' and 'object in place'.
const (
	// UploadStatusPending 表示已申请直传地址，对象尚未确认落地。 | UploadStatusPending indicates that the direct upload address has been applied for and the object has not yet been confirmed to land.
	UploadStatusPending int8 = 0
	// UploadStatusDone 表示对象已就位，可正常下载。 | UploadStatusDone indicates the object is in place and ready for normal download.
	UploadStatusDone int8 = 1
	// UploadStatusExpired 表示直传超期未完成，对象已由回收任务清理。 | UploadStatusExpired means the direct transfer has overdue and is not completed; the object has been cleaned up by the reclamation task.
	UploadStatusExpired int8 = 2
)

// File 对应 sys_file 一行记录。 | A File corresponds to one record in sys_file.
type File struct {
	ID           int64     `json:"id"`
	TenantID     int64     `json:"tenant_id"`
	FileName     string    `json:"file_name"`
	ObjectKey    string    `json:"object_key"`
	FileSize     int64     `json:"file_size"`
	ContentType  string    `json:"content_type"`
	MD5          string    `json:"md5,omitempty"`
	SHA256       string    `json:"sha256,omitempty"`
	BizType      string    `json:"biz_type,omitempty"`
	BizID        string    `json:"biz_id,omitempty"`
	CreatedBy    int64     `json:"created_by,omitempty"`
	UploadStatus int8      `json:"upload_status"`
	Deleted      bool      `json:"deleted"`
	CreateTime   time.Time `json:"create_time"`
	UpdateTime   time.Time `json:"update_time"`
}
