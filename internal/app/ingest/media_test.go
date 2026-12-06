package ingest

import (
	"context"
	"io"
	"path/filepath"
	"testing"
	"time"

	domainmessage "telegram-message-forward/internal/domain/message"
	"telegram-message-forward/internal/infra/mediastore"
)

// recordingStore 记录 PutFile 调用，不触碰真实文件系统。
type recordingStore struct {
	puts []string
}

func (s *recordingStore) PutFile(_ context.Context, key, srcPath string) (string, error) {
	s.puts = append(s.puts, srcPath)
	return filepath.Join("store", filepath.FromSlash(key)), nil
}
func (s *recordingStore) PublicURL(context.Context, string) (string, error) { return "", nil }
func (s *recordingStore) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, io.EOF
}
func (s *recordingStore) Cleanup(context.Context, time.Duration) (int, error) { return 0, nil }

func TestPersistMediaOnlyAcceptsSourceTempFiles(t *testing.T) {
	store := &recordingStore{}
	svc := newCursorService(&recordingCursor{}).UseMediaStore(store)
	trusted := filepath.Join(mediastore.SourceTempDir(), "telegram", "source_1", "1_0.jpg")
	outside := filepath.Join(filepath.Dir(mediastore.SourceTempDir()), "other", "secret.txt")
	escaped := filepath.Join(mediastore.SourceTempDir(), "..", "escape.txt")

	msg := &domainmessage.NormalizedMessage{SourceID: 1, Media: []domainmessage.Media{
		{Type: "photo", LocalPath: trusted, StorageKey: "telegram/source_1/1_0.jpg", DownloadStatus: "downloaded"},
		{Type: "document", LocalPath: outside, StorageKey: "telegram/source_1/2_0.txt", DownloadStatus: "downloaded"},
		{Type: "document", LocalPath: escaped, StorageKey: "telegram/source_1/3_0.txt"},
		{Type: "document", StorageKey: "telegram/source_9/4_0.txt"},
		{Type: "document", LocalPath: outside},
		{Type: "photo", RemoteURL: "https://example.com/a.jpg"},
	}}
	svc.persistMedia(context.Background(), msg)

	if len(store.puts) != 1 || store.puts[0] != trusted {
		t.Fatalf("只应收编临时目录内的文件，实际 %v", store.puts)
	}
	for i, m := range msg.Media[1:5] {
		if m.LocalPath != "" || m.StorageKey != "" {
			t.Fatalf("第 %d 个不可信引用应被清除: %+v", i+1, m)
		}
	}
	if msg.Media[1].DownloadStatus != "" {
		t.Fatalf("清除引用后不应保留 downloaded 状态: %+v", msg.Media[1])
	}
	if msg.Media[5].RemoteURL == "" {
		t.Fatal("URL 描述字段应保留")
	}
}

// 未配置媒体存储时同样不能把外部路径带进消息与投递快照。
func TestPersistMediaDropsUntrustedRefsWithoutStore(t *testing.T) {
	svc := newCursorService(&recordingCursor{})
	msg := &domainmessage.NormalizedMessage{SourceID: 1, Media: []domainmessage.Media{
		{Type: "document", LocalPath: filepath.Join(filepath.Dir(mediastore.SourceTempDir()), "x.txt"), StorageKey: "a/b.txt"},
	}}
	svc.persistMedia(context.Background(), msg)
	if msg.Media[0].LocalPath != "" || msg.Media[0].StorageKey != "" {
		t.Fatalf("应清除不可信引用: %+v", msg.Media[0])
	}
}
