package telegram

import (
	"testing"

	"github.com/gotd/td/tg"
)

func TestDialogPeerAndTopSkipsCommunityDialogs(t *testing.T) {
	peer := &tg.PeerChannel{ChannelID: 42}
	if got, top, ok := dialogPeerAndTop(&tg.Dialog{Peer: peer, TopMessage: 7}); !ok || got != peer || top != 7 {
		t.Fatalf("普通会话应返回 peer 与顶部消息: %v %d %v", got, top, ok)
	}
	if got, top, ok := dialogPeerAndTop(&tg.DialogFolder{Peer: peer, TopMessage: 9}); !ok || got != peer || top != 9 {
		t.Fatalf("文件夹会话应返回 peer 与顶部消息: %v %d %v", got, top, ok)
	}
	if _, _, ok := dialogPeerAndTop(&tg.DialogCommunity{CommunityID: 1}); ok {
		t.Fatal("社区会话不对应单个 peer，应跳过")
	}
	if offset, _, _ := nextDialogOffset([]tg.DialogClass{&tg.DialogCommunity{CommunityID: 1}}, nil, nil, nil); offset != nil {
		t.Fatal("只有社区会话时不应产生分页偏移")
	}
}
