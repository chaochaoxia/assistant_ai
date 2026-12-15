package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/storage"
	"assistant_ai/internal/repo"
	"github.com/google/uuid"
)

var (
	ErrAttachmentNotFound = errors.New("attachment not found")
	ErrUnsupportedImage   = errors.New("unsupported image format (only jpeg, png, webp allowed)")
	ErrImageTooLarge      = errors.New("image exceeds max allowed size")
	ErrTooManyImages      = errors.New("too many images in a single request")
)

var allowedImageMIMEs = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// LoadedImage 封装已通过归属校验并加载完毕的图片数据，供 Eino 多模态组装与消息记录使用。
type LoadedImage struct {
	Attachment model.Attachment
	ImageInput prompt.ImageInput
}

// FileService 负责图片上传校验、存储、多用户隔离读取与多模态数据加载。
type FileService struct {
	repo                repo.AttachmentRepository
	store               storage.Storage
	maxFileSizeBytes    int64
	maxImagesPerRequest int
}

// NewFileService 创建文件服务。
func NewFileService(
	attRepo repo.AttachmentRepository,
	store storage.Storage,
	maxFileSizeBytes int64,
	maxImagesPerRequest int,
) *FileService {
	if maxFileSizeBytes <= 0 {
		maxFileSizeBytes = 5 * 1024 * 1024
	}
	if maxImagesPerRequest <= 0 {
		maxImagesPerRequest = 3
	}
	return &FileService{
		repo:                attRepo,
		store:               store,
		maxFileSizeBytes:    maxFileSizeBytes,
		maxImagesPerRequest: maxImagesPerRequest,
	}
}

// UploadImage 校验真实图片格式与大小，落盘并记录到当前用户的 attachments 表。
func (s *FileService) UploadImage(ctx context.Context, userID, fileName string, data []byte) (*model.Attachment, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty file")
	}
	if int64(len(data)) > s.maxFileSizeBytes {
		return nil, fmt.Errorf("%w: max %d MB", ErrImageTooLarge, s.maxFileSizeBytes/(1024*1024))
	}

	mimeType := http.DetectContentType(data)
	ext, ok := allowedImageMIMEs[mimeType]
	if !ok {
		return nil, fmt.Errorf("%w: got %s", ErrUnsupportedImage, mimeType)
	}

	sum := sha256.Sum256(data)
	id := uuid.NewString()
	now := time.Now()
	storageKey := fmt.Sprintf("%04d/%02d/%s%s", now.Year(), now.Month(), id, ext)

	if err := s.store.Put(ctx, storageKey, data); err != nil {
		return nil, fmt.Errorf("store image failed: %w", err)
	}

	cleanName := filepath.Base(strings.TrimSpace(fileName))
	if cleanName == "." || cleanName == "" || cleanName == "/" {
		cleanName = id + ext
	}

	att := &model.Attachment{
		ID:         id,
		UserID:     userID,
		FileName:   cleanName,
		MimeType:   mimeType,
		SizeBytes:  int64(len(data)),
		StorageKey: storageKey,
		SHA256:     hex.EncodeToString(sum[:]),
	}
	if err := s.repo.Create(ctx, att); err != nil {
		_ = s.store.Delete(ctx, storageKey)
		return nil, fmt.Errorf("save attachment metadata failed: %w", err)
	}
	return att, nil
}

// GetImageData 按 user_id 强隔离读取图片原始字节（供前端预览）。
func (s *FileService) GetImageData(ctx context.Context, userID, fileID string) (*model.Attachment, []byte, error) {
	att, err := s.repo.FindByID(ctx, userID, fileID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, nil, ErrAttachmentNotFound
		}
		return nil, nil, err
	}
	data, err := s.store.Get(ctx, att.StorageKey)
	if err != nil {
		return nil, nil, err
	}
	return att, data, nil
}

// LoadUserImages 批量校验图片归属当前用户并加载为 Eino 多模态 ImageInput（严格保持传入顺序）。
func (s *FileService) LoadUserImages(ctx context.Context, userID string, imageIDs []string) ([]LoadedImage, error) {
	cleaned := dedupeNonEmpty(imageIDs)
	if len(cleaned) == 0 {
		return nil, nil
	}
	if len(cleaned) > s.maxImagesPerRequest {
		return nil, fmt.Errorf("%w: max %d images", ErrTooManyImages, s.maxImagesPerRequest)
	}

	atts, err := s.repo.FindByIDs(ctx, userID, cleaned)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]model.Attachment, len(atts))
	for _, a := range atts {
		byID[a.ID] = a
	}

	out := make([]LoadedImage, 0, len(cleaned))
	for _, id := range cleaned {
		att, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrAttachmentNotFound, id)
		}
		raw, err := s.store.Get(ctx, att.StorageKey)
		if err != nil {
			return nil, fmt.Errorf("load image %s failed: %w", id, err)
		}
		out = append(out, LoadedImage{
			Attachment: att,
			ImageInput: prompt.ImageInput{
				Base64Data: base64.StdEncoding.EncodeToString(raw),
				MIMEType:   att.MimeType,
			},
		})
	}
	return out, nil
}

// MaxFileSizeBytes 返回单文件最大允许字节数（供 Handler 限制读取上限）。
func (s *FileService) MaxFileSizeBytes() int64 {
	return s.maxFileSizeBytes
}

func dedupeNonEmpty(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		t := strings.TrimSpace(id)
		if t == "" {
			continue
		}
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}
