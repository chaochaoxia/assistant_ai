package storage

import "context"

// Storage 抽象文件存储接口。当前默认使用 LocalStorage，后续接入阿里云 OSS / MinIO 只需实现此接口即可无缝切换。
type Storage interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}
