package dispatch

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	domainmessage "telegram-message-forward/internal/domain/message"
	"telegram-message-forward/internal/infra/mediastore"
)

// 投递时只读取媒体目录与 Source 临时目录内的文件，其他本地路径一律忽略。
func TestTrustedMediaDropsPathsOutsideMediaRoots(t *testing.T) {
	mediaDir := t.TempDir()
	manager := mediastore.NewManager()
	manager.Swap(mediastore.NewLocal(mediaDir, "", []byte("k"), time.Hour), mediastore.NewLocal(mediaDir, "", []byte("k"), time.Hour), time.Hour)
	w := &Worker{log: slog.New(slog.DiscardHandler), media: manager}

	in := []domainmessage.Media{
		{Type: "photo", LocalPath: filepath.Join(mediaDir, "telegram", "a.jpg")},
		{Type: "photo", LocalPath: filepath.Join(mediastore.SourceTempDir(), "telegram", "b.jpg")},
		{Type: "document", LocalPath: filepath.Join(t.TempDir(), "outside.txt"), StorageKey: "telegram/source_1/c.txt"},
		{Type: "document", LocalPath: filepath.Join(mediaDir, "..", "escape.txt")},
	}
	out := w.trustedMedia(in)
	if out[0].LocalPath == "" || out[1].LocalPath == "" {
		t.Fatalf("受信目录内的路径应保留: %+v", out[:2])
	}
	if out[2].LocalPath != "" || out[3].LocalPath != "" {
		t.Fatalf("受信目录外的路径应被清除: %+v", out[2:])
	}
	if out[2].StorageKey == "" {
		t.Fatal("StorageKey 应保留，以便从存储层恢复文件")
	}
	if in[2].LocalPath == "" {
		t.Fatal("不应修改原始切片")
	}
}
