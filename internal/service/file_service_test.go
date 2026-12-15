package service_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/storage"
	"assistant_ai/internal/repo"
	"assistant_ai/internal/service"
)

type stubAttRepo struct {
	mu   sync.Mutex
	byID map[string]*model.Attachment
}

func newStubAttRepo() *stubAttRepo {
	return &stubAttRepo{byID: make(map[string]*model.Attachment)}
}

func (r *stubAttRepo) Create(_ context.Context, att *model.Attachment) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if att.CreatedAt.IsZero() {
		att.CreatedAt = time.Now()
	}
	cp := *att
	r.byID[att.ID] = &cp
	return nil
}

func (r *stubAttRepo) FindByID(_ context.Context, userID, id string) (*model.Attachment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	att, ok := r.byID[id]
	if !ok || att.UserID != userID {
		return nil, repo.ErrNotFound
	}
	cp := *att
	return &cp, nil
}

func (r *stubAttRepo) FindByIDs(_ context.Context, userID string, ids []string) ([]model.Attachment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []model.Attachment
	for _, id := range ids {
		if att, ok := r.byID[id]; ok && att.UserID == userID {
			out = append(out, *att)
		}
	}
	return out, nil
}

func (r *stubAttRepo) ListExpired(_ context.Context, before time.Time, limit int) ([]model.Attachment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []model.Attachment
	for _, att := range r.byID {
		if att.CreatedAt.Before(before) {
			out = append(out, *att)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (r *stubAttRepo) DeleteByIDs(_ context.Context, ids []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		delete(r.byID, id)
	}
	return nil
}

func TestFileServiceCleanupExpired(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := storage.NewLocalStorage(dir)
	if err != nil {
		t.Fatalf("NewLocalStorage failed: %v", err)
	}
	attRepo := newStubAttRepo()
	svc := service.NewFileService(attRepo, store, 5*1024*1024, 3)

	// 生成示例 PNG
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 10, G: 200, B: 185, A: 255})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)

	// 上传 2 张图：1 张改为 8 天前（应被清理），1 张保留当前时间（应保留）
	oldAtt, err := svc.UploadImage(ctx, "u1", "old.png", buf.Bytes())
	if err != nil {
		t.Fatalf("upload old image failed: %v", err)
	}
	freshAtt, err := svc.UploadImage(ctx, "u1", "fresh.png", buf.Bytes())
	if err != nil {
		t.Fatalf("upload fresh image failed: %v", err)
	}

	attRepo.mu.Lock()
	attRepo.byID[oldAtt.ID].CreatedAt = time.Now().Add(-8 * 24 * time.Hour)
	attRepo.mu.Unlock()

	deleted, err := svc.CleanupExpired(ctx, 7)
	if err != nil {
		t.Fatalf("CleanupExpired failed: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 expired attachment deleted, got %d", deleted)
	}

	// 验证旧图磁盘文件与数据库记录均已删除
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(oldAtt.StorageKey))); !os.IsNotExist(err) {
		t.Errorf("expected old file removed from disk, got err=%v", err)
	}
	if _, err := attRepo.FindByID(ctx, "u1", oldAtt.ID); err == nil {
		t.Errorf("expected old attachment row deleted from repo")
	}

	// 验证新图磁盘文件与数据库记录均完好保留
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(freshAtt.StorageKey))); err != nil {
		t.Errorf("expected fresh file preserved on disk, got err=%v", err)
	}
	if _, err := attRepo.FindByID(ctx, "u1", freshAtt.ID); err != nil {
		t.Errorf("expected fresh attachment preserved in repo: %v", err)
	}
}
