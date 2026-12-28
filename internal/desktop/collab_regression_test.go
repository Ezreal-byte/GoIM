package desktop

import (
	"fmt"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
	"math"
	"strings"
	"testing"
)

func TestQuickSwitchUnicodeAndDetachedHistory(t *testing.T) {
	for _, prefix := range []string{"Ⱥ", "İ", "K", "中文🚀"} {
		text := strings.Repeat(prefix, 80) + "NeEdLe"
		if got := quickSwitchSnippet(text, "needle", 48); !strings.Contains(got, "NeEdLe") {
			t.Fatalf("lost hit %q", got)
		}
	}
	s := shellTestState(t)
	s.Messages = append(s.Messages, domain.Message{ID: "jump", Kind: "text", ConversationID: "conv-alice", SenderID: "peer-a", Text: "needle"})
	main := newShellTestHarness(t, s)
	child := newShellTestHarness(t, s)
	child.ui.selectConversation("conv-alice")
	child.ui.chatFind.open = true
	child.ui.chatFind.query = "unrelated"
	main.ui.detached["conv-alice"] = true
	main.ui.locateHistory = child.ui.locateChatMessage
	main.ui.openQuickSwitch()
	q := &main.ui.quickSwitch
	q.query.SetText("needle")
	main.ui.filterQuickSwitch(true)
	if len(q.messages) != 1 {
		t.Fatal("missing hit")
	}
	main.ui.chooseQuickSwitch(q.count() - 1)
	if child.ui.highlightMessageID != "jump" || child.ui.chatFind.open || child.ui.chatScrollToEnd || q.index != nil || q.messages != nil {
		t.Fatal("detached message not revealed or results not released")
	}
	updateTestState(child, func(s *domain.State) { s.Messages[len(s.Messages)-1].Recalled = true })
	if child.ui.highlightMessageID != "" || child.ui.locateMessageID != "" {
		t.Fatal("stale highlight")
	}
}

func TestUnreadMentionWindowAndPresentationCleanup(t *testing.T) {
	s := shellTestState(t)
	for i := range s.Conversations {
		if s.Conversations[i].ID == "conv-group" {
			s.Conversations[i].Unread = 1
		}
	}
	s.Messages = []domain.Message{
		{ID: "older", ConversationID: "conv-group", Kind: "text", SenderID: "peer-a", Text: "@所有人 old", Reactions: []domain.MessageReaction{{Emoji: "👍", PeerIDs: []string{"peer-a"}}}},
		{ID: "latest", ConversationID: "conv-group", Kind: "text", SenderID: "peer-a", Recalled: true},
	}
	h := newShellTestHarness(t, s)
	u := h.ui
	u.selectConversation("conv-group")
	if u.convHasUnreadMention["conv-group"] || len(u.messageReactionIDs) != 1 {
		t.Fatal("recalled unread counted as an older mention")
	}
	u.rememberRecalledText("conv-group", "older", "private")
	u.forgetRecalledText("older")
	u.rememberRecalledText("conv-group", "older", "private")
	if len(u.recalledOrder) != 1 {
		t.Fatal("duplicate recall cache key")
	}
	updateTestState(h, func(s *domain.State) { s.Messages = nil })
	if len(u.recalledOrder)+len(u.recalledText)+len(u.messageReactionIDs)+len(u.messageReactionTips)+len(u.reactionChips)+len(u.hoverBar.targets) != 0 {
		t.Fatal("stale presentation data")
	}
	for _, m := range u.messages[:cap(u.messages)] {
		if m.Text != "" {
			t.Fatal("message retained past slice end")
		}
	}
}

func TestMosaicFitsCircleAndStatusTextContrast(t *testing.T) {
	for _, size := range []float32{24, 32, 36, 40, 48, 64} {
		for _, count := range []int{2, 3, 4} {
			gap := float32(1.5)
			if size >= 46 {
				gap = 2
			}
			d := mosaicTileDiameter(size, gap, count)
			offset := float64(d + gap)
			if count > 2 {
				offset *= math.Sqrt2
			}
			if d <= 0 || offset+float64(d) > float64(size-3)+0.001 {
				t.Fatalf("mosaic size %v count %d", size, count)
			}
		}
	}
	linear := func(v float32) float64 {
		if v <= 0.04045 {
			return float64(v) / 12.92
		}
		return math.Pow((float64(v)+0.055)/1.055, 2.4)
	}
	luminance := func(c ui.Color) float64 { return .2126*linear(c.Red) + .7152*linear(c.Green) + .0722*linear(c.Blue) }
	for _, preset := range themePresets {
		p := preset.variant.toPalette()
		for _, bg := range []ui.Color{p.sidebar, p.header, p.selected} {
			for _, fg := range []ui.Color{p.successText, p.dangerText} {
				a, b := luminance(fg)+.05, luminance(bg)+.05
				if ratio := max(a, b) / min(a, b); ratio < 4.5 {
					t.Errorf("%s contrast %.2f fg=%v bg=%v", preset.id, ratio, fg, bg)
				}
			}
		}
	}
}

func TestQuickSwitchLazyIndexLifetime(t *testing.T) {
	u := &UI{}
	u.state.Conversations = []domain.Conversation{{ID: "c", Kind: "direct"}}
	u.state.Messages = make([]domain.Message, quickSwitchAsyncThreshold)
	u.state.Messages[0] = domain.Message{ID: "first", ConversationID: "c", Kind: "text", Text: "hello world"}
	u.openQuickSwitch()
	q := &u.quickSwitch
	if q.index != nil || q.build != nil || q.conversations != nil {
		t.Fatal("empty search scanned history")
	}
	q.query.SetText("hello")
	u.filterQuickSwitch(true)
	job := q.build
	if job == nil {
		t.Fatal("large index built synchronously")
	}
	q.query.SetText("world")
	u.filterQuickSwitch(true)
	<-job.ready
	u.filterQuickSwitch(false)
	if len(q.messages) != 1 || q.messages[0].messageID != "first" {
		t.Fatal("missing asynchronous result")
	}
	u.state.Revision++
	u.state.Messages[0].Recalled = true
	u.filterQuickSwitch(false)
	if len(q.messages) != 0 {
		t.Fatal("stale hit")
	}
	job = q.build
	<-job.ready
	u.filterQuickSwitch(false)
	if len(q.messages) != 0 || q.index[0].raw != "" {
		t.Fatal("retained recalled text")
	}
	u.state.Revision++
	u.filterQuickSwitch(false)
	job = q.build
	u.closeQuickSwitch()
	<-job.ready
	if q.index != nil || q.build != nil || q.messages != nil {
		t.Fatal("closed dialog retained results")
	}
}

func BenchmarkQuickSwitchHistory(b *testing.B) {
	for _, n := range []int{10000, 100000} {
		u := &UI{}
		u.state.Conversations = []domain.Conversation{{ID: "c", Kind: "direct"}}
		u.state.Messages = make([]domain.Message, n)
		for i := range u.state.Messages {
			u.state.Messages[i] = domain.Message{ID: fmt.Sprint(i), ConversationID: "c", Kind: "text", Text: "项目进展 Status update"}
		}
		u.state.Messages[0].Text = "needle"
		b.Run(fmt.Sprintf("%d/open", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				u.openQuickSwitch()
				u.closeQuickSwitch()
			}
		})
		b.Run(fmt.Sprintf("%d/cold", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				u.quickSwitch.index = nil
				u.indexQuickSwitchMessages()
				<-u.quickSwitch.build.ready
				u.quickSwitchIndexReady()
			}
		})
		u.indexQuickSwitchMessages()
		<-u.quickSwitch.build.ready
		u.quickSwitchIndexReady()
		for _, query := range []string{"absent", "needle"} {
			b.Run(fmt.Sprintf("%d/%s", n, query), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					u.quickSwitch.messages = u.quickSwitch.messages[:0]
					u.collectQuickSwitchMessages(query)
				}
			})
		}
	}
}
