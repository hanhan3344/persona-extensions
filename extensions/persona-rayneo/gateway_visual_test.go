package main

import (
	"fmt"
	"html"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/sdk/go/wire"
)

func checkVisualView(t *testing.T, v *wire.View) {
	t.Helper()
	checkJournalNodes(t, v)
	if err := wire.CheckView(v); err != nil {
		t.Fatal(err)
	}
	raw := encode(v)
	if err := wire.CheckViewJSON(raw); err != nil {
		t.Fatal(err)
	}
	if _, err := wire.DecodeCheckedStreamViewJSON(raw); err != nil {
		t.Fatal(err)
	}
}

func TestGatewayVisualMarkdown(t *testing.T) {
	text := "* _ # [ ] ( ) < > ` ~ \\ ![图](http://example.invalid) <mailto:a@example.invalid> www.example.invalid &lt;"
	safe := escapeMarkdownInline(text)
	if html.UnescapeString(safe) != text || strings.ContainsAny(safe, "*_[()]<>`~\\:@.") || strings.Contains(escapeMarkdownInline("标题\n> 引用"), "\n") {
		t.Fatal(safe)
	}
	s, hub, _ := rdDigestEnv(t)
	g := segment{Key: hashID("visual"), Scene: "meeting", To: 60000}
	fact := recordDisplayV2Fact{text: text, evidence: []recordDisplayV2Evidence{{quote: text}}}
	p := recordDisplayV2Prepared{title: "会议", summary: &fact, decisions: []recordDisplayV2Fact{fact}, followups: []recordDisplayV2Fact{fact}, location: &recordDisplayV2Fact{text: "展厅"}, source: &recordDisplayV2Fact{text: "现场记录"}}
	for _, platform := range rdJournalPlatforms {
		v := &wire.View{}
		st := readerState{Key: g.Key, Day: "2026-01-01"}
		s.episodeHeader(v, g, time.UTC, st, "", p)
		gatewaySummaryStream(v, g, p, time.UTC, &st)
		fitJournal(v, platform)
		checkVisualView(t, v)
		checkVisualLayout(t, v, platform)
		if len(v.Sections[0].Items[0].Facts) != 5 || v.Sections[1].Items[0].Text != "**"+safe+"**" || !strings.HasSuffix(v.Sections[2].Items[1].Text, safe) || v.Sections[3].Items[0].Text != safe {
			t.Fatal("unsafe markdown or missing facts")
		}
	}
	if hub.callCount() != 0 {
		t.Fatal("model called")
	}
}
func checkVisualLayout(t *testing.T, v *wire.View, platform string) {
	t.Helper()
	wide := platform == "web" || platform == "mac"
	if wide && v.Layout != wire.LayoutSplit || !wide && v.Layout != wire.LayoutStack {
		t.Fatal(platform, v.Layout)
	}
	for _, sec := range v.Sections {
		if !wide && sec.Pane != "" {
			t.Fatal("stack pane")
		}
		if wide {
			want := wire.PaneMain
			switch sec.Key {
			case "overview-day", "review-day", "episode", "decisions", "followups", "raw-link", "manage", "unorganized":
				want = wire.PaneSide
			}
			if sec.Pane != want {
				t.Fatal(sec.Key, sec.Pane)
			}
		}
		if platform != "android" {
			continue
		}
		if sec.Icon+sec.IconColor != "" {
			t.Fatal(sec.Key)
		}
		for _, c := range sec.Items {
			if c.Icon+c.IconColor != "" || c.Badge != nil && c.Badge.Color != "" {
				t.Fatal(c.Key)
			}
			for _, b := range c.Badges {
				if b.Color != "" {
					t.Fatal(c.Key)
				}
			}
			for _, tile := range c.Tiles {
				if tile.Color+tile.Icon != "" || tile.Badge != nil && tile.Badge.Color != "" {
					t.Fatal(tile.Key)
				}
			}
		}
	}
}
func TestGatewayVisualDay(t *testing.T) {
	var entries []gatewayEntry
	fact := recordDisplayV2Fact{text: "核对场地。"}
	for i, h := range []int{8, 9, 10, 12, 14, 18} {
		at := int64(h * 3600000)
		g := segment{Key: hashID(fmt.Sprint(i)), Scene: "unknown", From: at, To: at + int64([]int{0, 5, 25, 1, 4, 4}[i])*60000}
		p := recordDisplayV2Prepared{title: fmt.Sprintf("记录%d", i), summary: &fact}
		switch i {
		case 1:
			p.title = "接口测试"
		case 3:
			p.decisions = []recordDisplayV2Fact{fact}
			p.followups = []recordDisplayV2Fact{fact}
		case 4:
			g.Lines = make([]line, 80)
			for range 5 {
				p.chapters = append(p.chapters, recordDisplayV2ChapterOut{title: "地铁路线"})
			}
		case 5:
			g.Lines = make([]line, 30)
		}
		e := gatewayEntry{g, p}
		if e.level() != []gatewayLevel{brief, standard, focus, focus, focus, standard}[i] {
			t.Fatal(i)
		}
		entries = append(entries, e)
	}
	for _, platform := range rdJournalPlatforms {
		v := &wire.View{Title: "智记"}
		gatewayDayPage(v, entries, nil, time.UTC, &readerState{}, "今天", "1970-01-01")
		fitJournal(v, platform)
		checkVisualView(t, v)
		checkVisualLayout(t, v, platform)
		overview := v.Sections[0].Items
		if len(overview[0].Badges) != 4 || len(overview[1].Stats) != 4 || overview[1].Stats[1].Value != "3 场" || overview[2].Kind != wire.ChartKindBar || len(overview[2].Series[0].Points) != 6 || overview[2].Series[0].Points[0].Value != 1 {
			t.Fatal(platform, "overview")
		}
		review := v.Sections[1]
		grid := v.Sections[2].Items[0]
		if len(review.Items) != 2 || review.Footer != gatewayFollowupBoundary || review.Items[0].Badge.Tone != wire.ToneCaution || review.Items[1].Badge.Tone != wire.TonePositive || grid.MaxColumns != 2 || len(grid.Tiles) != 4 || !grid.Tiles[0].Active || grid.Tiles[0].Action.Push.State != review.Items[0].Action.Push.State || grid.Tiles[0].Title != "记录3" {
			t.Fatal(platform, "highlights")
		}
		for i, name := range []string{"清晨", "上午", "午间", "下午", "晚间"} {
			if !strings.HasPrefix(v.Sections[3+i].Title, name) {
				t.Fatal(name)
			}
		}
		morning := v.Sections[4].Items
		if len(v.Sections[3].Items) != 1 || v.Sections[3].Items[0].Badge != nil || morning[1].Style != "secondary" || morning[2].Type != wire.ComponentDivider || morning[4].Type != wire.ComponentMarkdown || !strings.HasSuffix(v.Sections[6].Items[2].Text, "+1 章") {
			t.Fatal("tier presentation")
		}
		if platform != "android" && (morning[0].Icon != "code" || v.Sections[6].Items[0].Icon != "car") {
			t.Fatal("topic icons")
		}
	}
	if len(gatewayOverview(entries[:2], time.UTC, "").Items) != 2 || len(gatewayOverview([]gatewayEntry{entries[0], entries[0], entries[0]}, time.UTC, "").Items) != 2 {
		t.Fatal("redundant chart")
	}
}
func TestGatewayVisualPrompt(t *testing.T) {
	for _, phrase := range []string{"最有价值的实质主题", "不得让广播噪音抢占标题首位", "除非整段仅有广播噪音", "summary.text 和每章 summary", "这段转写是围绕", "转写围绕", "转写主要围绕", "转写内容较零散", "说话人未知，不做身份归因，不编造结论或待办"} {
		if !strings.Contains(recordModelOutputRules, phrase) {
			t.Error(phrase)
		}
	}
}
