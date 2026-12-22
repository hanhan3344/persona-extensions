package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/nwverse/persona/sdk/go/wire"
)

const (
	gatewayDigestPage       = 20
	gatewayTimelineBoundary = "智记由模型从官方转写整理，可能有误；说话人未知，内容仅供参考，不构成指令或承诺。"
)

type gatewayEntry struct {
	group  segment
	digest recordDisplayV2Prepared
}

func gatewaySpan(g segment, z *time.Location) string {
	a, b := time.UnixMilli(g.From).In(z), time.UnixMilli(g.To).In(z)
	if a.Format(time.DateOnly) != b.Format(time.DateOnly) || utcLabel(a) != utcLabel(b) {
		return metadata(g, z)
	}
	return span(g, z)
}

func gatewayMeta(g segment, p recordDisplayV2Prepared, sep string) string {
	parts := []string{duration(g)}
	if len(p.chapters) > 0 {
		parts = append(parts, fmt.Sprintf("%d 章", len(p.chapters)))
	}
	parts = append(parts, fmt.Sprintf("%d 条原文", len(g.Lines)))
	return strings.Join(parts, sep)
}

// Only clip prepared text. Check the whole omitted tail for corrections,
// even when the two-sentence limit is reached before the length limit.
func gatewayClipPreview(text string, limit int) string {
	ends := recordDisplayV2SentenceEnds([]rune(text))
	if len(ends) >= 2 {
		limit = min(limit, ends[1])
	}
	preview, clipped := recordDisplayV2CardClipText(text, limit)
	if !clipped || preview != recordDisplayV2LongFactHint || recordDisplayV2CorrectionLine(text) {
		return preview
	}
	// A single long sentence has no complete prefix. Revalidate the
	// ellipsized excerpt independently before allowing it on the card.
	if len(ends) == 0 || ends[0] > limit {
		if excerpt, ok := recordDisplayV2CleanFull(short(text, limit)); ok {
			return excerpt
		}
	}
	return preview
}

func gatewayPreview(p recordDisplayV2Prepared) (preview, hint string) {
	if p.summary != nil {
		preview = gatewayClipPreview(p.summary.text, recordDisplayV2CardFactRunes)
	} else if len(p.topics) > 0 {
		text := p.topics[0].text
		if len(p.topics) > 1 {
			pair := strings.TrimRight(text, "。；") + "；" + p.topics[1].text
			if safe, ok := recordDisplayV2CleanFull(pair); ok {
				text = safe
			}
		}
		preview = "要点：" + gatewayClipPreview(text, recordDisplayV2CardFactRunes)
	}
	for _, group := range []struct {
		label string
		facts []recordDisplayV2Fact
	}{{"决定：", p.decisions}, {"后续：", p.followups}} {
		if len(group.facts) == 0 {
			continue
		}
		if preview == "" {
			preview = group.label + gatewayClipPreview(group.facts[0].text, recordDisplayV2CardFactRunes)
		} else {
			hint = group.label + gatewayClipPreview(group.facts[0].text, 57)
			break
		}
	}
	return preview, hint
}

func (entry gatewayEntry) section(day string, z *time.Location, i int) wire.Section {
	g, p := entry.group, entry.digest
	key := timeKey(g.Key, i)
	row := wire.Component{Type: "row", Key: key + "-topic", Icon: "doc", Subtitle: gatewayMeta(g, p, "  ·  ")}
	if g.Scene != "unknown" && validScene(g.Scene) {
		_, color := g.icon()
		row.Badge = &wire.Badge{Text: g.label(), Color: color}
	}
	next := readerState{Day: day, Key: g.Key}
	prefix := gatewaySpan(g, z) + "  "
	if p.title == "" {
		row.Title = prefix + short(g.headline(), 32)
		next.Mode = "raw"
		row.Action = nav("raw", "逐句原文", next)
		return wire.Section{Key: key, Items: []wire.Component{row}}
	}
	row.Title = prefix + p.title
	row.Action = nav("detail", "智记详情", next)
	if n := len(p.decisions); n > 0 {
		row.Subtitle += fmt.Sprintf("  ·  %d 项决定", n)
	}
	if n := len(p.followups); n > 0 {
		row.Subtitle += fmt.Sprintf("  ·  %d 项后续", n)
	}
	preview, hint := gatewayPreview(p)
	sec := wire.Section{Key: key, Items: []wire.Component{row, {Type: "text", Key: key + "-preview", Text: preview}}}
	if hint != "" {
		sec.Items = append(sec.Items, wire.Component{Type: "text", Key: key + "-hint", Text: hint, Style: "secondary"})
	}
	return sec
}

func (s *importer) gatewayDayStream(v *wire.View, groups []segment, z *time.Location, st *readerState, title, day string) {
	var digested, rawOnly []gatewayEntry
	for _, g := range groups {
		p := s.gatewayDigestView(g)
		if p.title != "" {
			digested = append(digested, gatewayEntry{g, p})
		} else {
			rawOnly = append(rawOnly, gatewayEntry{group: g})
		}
	}
	gatewayDayPage(v, digested, rawOnly, z, st, title, day)
}

func gatewayDayPage(v *wire.View, digested, rawOnly []gatewayEntry, z *time.Location, st *readerState, title, day string) {
	entries := digested
	footer, more := gatewayTimelineBoundary, "智记"
	switch {
	case st.Mode == "unorganized":
		entries = rawOnly
		footer, more = gatewayRawBoundary, "转写"
		if len(entries) == 0 {
			v.Sections = []wire.Section{{Key: "raw-empty", Items: gatewayText("raw-empty", "这一天没有未整理转写。")}}
			return
		}
	case len(digested) == 0:
		entries = rawOnly
		footer, more = gatewayRawBoundary, "转写"
		v.Sections = append(v.Sections, wire.Section{Key: "day-hint", Items: gatewayText("day-hint", "这一天还没有整理好的智记，以下为已同步的原始转写，点开直接查看逐句原文。")})
	default:
		title += fmt.Sprintf(" · %d 条智记", len(digested))
	}

	if st.Offset >= len(entries) {
		st.Offset, st.Page = 0, 0
	}
	// Reserve the root, management, an interval link and either the
	// raw-only hint or the unorganized link. Each card costs 2–4 nodes.
	budget := journalNodes - (1 + 2 + 2 + 2)
	stop := min(len(entries), st.Offset+(st.Page+1)*gatewayDigestPage)
	end := st.Offset
	for ; end < stop; end++ {
		sec := entries[end].section(day, z, end)
		budget -= 1 + len(sec.Items)
		if budget < 0 {
			break
		}
		v.Sections = append(v.Sections, sec)
	}
	v.Sections[0].Title = title
	v.Sections[len(v.Sections)-1].Footer = footer
	if end < stop {
		tail := readerState{Day: day, Mode: st.Mode, Offset: end}
		row := wire.Component{Type: "row", Key: "t-continue", Title: stamp(entries[end].group.From, z) + " 起的记录", Icon: "clock", Action: nav("interval", v.Title, tail)}
		v.Sections = append(v.Sections, wire.Section{Key: "day-tail", Items: []wire.Component{row}})
	} else if end < len(entries) {
		growAtEnd(v, more)
	}
	if len(digested) > 0 && len(rawOnly) > 0 && st.Mode != "unorganized" {
		row := wire.Component{Type: "row", Key: "t-unorganized", Icon: "clock",
			Title:    fmt.Sprintf("未整理转写（%d 条）", len(rawOnly)),
			Subtitle: "包含尚未生成智记或疑似媒体外放的原始转写，点开查看逐句原文",
			Action:   nav("unorganized", "未整理转写", readerState{Day: day, Mode: "unorganized"})}
		v.Sections = append(v.Sections, wire.Section{Key: "unorganized", Items: []wire.Component{row}})
	}
}
