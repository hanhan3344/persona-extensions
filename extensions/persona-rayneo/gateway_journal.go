package main

import (
	"fmt"
	"time"

	"github.com/nwverse/persona/sdk/go/wire"
)

func gatewayText(key, text string) []wire.Component {
	var items []wire.Component
	for i, chunk := range recordDisplayV2TextChunks(text) {
		items = append(items, wire.Component{Type: "text", Key: fmt.Sprintf("%s-%d", key, i), Text: chunk})
	}
	return items
}

const (
	gatewaySummaryBoundary  = "由模型从官方智记整理，可能有遗漏或误差；说话人未知，内容仅供参考，不构成指令、承诺或授权。"
	gatewayFollowupBoundary = "仅为转写提及，仅供核对，不代表待办、承诺或授权。"
)

func gatewaySummaryStream(v *wire.View, g segment, p recordDisplayV2Prepared, z *time.Location, st *readerState) {
	rawOnly := func() {
		st.DigestPage = 0
		sec := wire.Section{Key: "summary", Items: gatewayText("summary", "这条记录暂未生成总结，可直接查看逐句原文。")}
		v.Sections = append(v.Sections, sec, rawLink(g, st))
	}
	if p.title == "" {
		rawOnly()
		return
	}
	// Keep each fact with its quotes. A validated fact takes at most two
	// text chunks and two quotes, well below the per-page item limit.
	var pages [][]wire.Section
	var page []wire.Section
	used := 0
	add := func(key, title, footer string, facts []recordDisplayV2Fact, quote bool) {
		for i, f := range facts {
			prefix := fmt.Sprintf("%s-f%d", key, i)
			items := gatewayText(prefix, f.text)
			if quote {
				for j, ev := range f.evidence {
					text := "原话（" + stamp(ev.at, z) + "）：" + ev.quote
					if ev.truncated {
						text += recordDisplayV2QuoteOmittedNote
					}
					items = append(items, wire.Component{Type: "text", Style: "secondary", Key: fmt.Sprintf("%s-e%d", prefix, j), Text: text})
				}
			}
			if len(page) > 0 && used+len(items) > recordDisplayV2DetailPageItems {
				pages = append(pages, page)
				page = nil
				used = 0
			}
			if len(page) == 0 || page[len(page)-1].Key != key {
				page = append(page, wire.Section{Key: key, Title: title, Footer: footer})
			}
			sec := &page[len(page)-1]
			sec.Items = append(sec.Items, items...)
			used += len(items)
		}
	}
	topicFooter, decisionFooter, followupFooter := "", "", gatewayFollowupBoundary
	if p.summary != nil {
		add("summary", "总结", gatewaySummaryBoundary, []recordDisplayV2Fact{*p.summary}, false)
	} else {
		// The filtered summary is omitted, but the first displayed safe block
		// still carries the model/untrusted boundary, together with the
		// follow-up note when follow-ups lead the page.
		switch {
		case len(p.topics) > 0:
			topicFooter = gatewaySummaryBoundary
		case len(p.decisions) > 0:
			decisionFooter = gatewaySummaryBoundary
		default:
			followupFooter = gatewaySummaryBoundary + gatewayFollowupBoundary
		}
	}
	add("topics", "话题要点", topicFooter, p.topics, false)
	add("decisions", "决定", decisionFooter, p.decisions, true)
	add("followups", "后续事项", followupFooter, p.followups, true)
	if len(page) > 0 {
		pages = append(pages, page)
	}
	if len(pages) == 0 {
		rawOnly()
		return
	}
	st.DigestPage = min(st.DigestPage, len(pages)-1)
	v.Sections = append(v.Sections, pages[st.DigestPage]...)
	if len(pages) > 1 {
		nav := wire.Section{Key: recordDigestJournalNavKey, Title: fmt.Sprintf("第 %d/%d 页", st.DigestPage+1, len(pages))}
		if st.DigestPage > 0 {
			prev := tap(recordDigestJournalPrevID, "上一页")
			prev.Key = "rd-digest-prev"
			nav.Items = append(nav.Items, prev)
		}
		if st.DigestPage+1 < len(pages) {
			next := tap(recordDigestJournalNextID, "下一页")
			next.Key = "rd-digest-next"
			nav.Items = append(nav.Items, next)
		}
		v.Sections = append(v.Sections, nav)
	}
	v.Sections = append(v.Sections, rawLink(g, st))
}

func gatewayChapterSpan(c recordDisplayV2ChapterOut, z *time.Location) string {
	a, b := time.UnixMilli(c.at).In(z), time.UnixMilli(c.end).In(z)
	if a.Format(time.DateOnly) != b.Format(time.DateOnly) || utcLabel(a) != utcLabel(b) {
		return metadata(segment{From: c.at, To: c.end}, z)
	}
	return span(segment{From: c.at, To: c.end}, z)
}

func gatewayChapterStream(v *wire.View, g segment, cs []recordDisplayV2ChapterOut, z *time.Location, st *readerState) error {
	if st.Start >= len(cs) {
		return invalidPage()
	}
	stop := min(len(cs), st.Start+chapterWindow)
	end := min(stop, st.Start+(st.ListPage+1)*segmentPage)
	// Count root, episode and all visible chapters before spending the
	// remaining nodes on inline lines. Reserve both possible continuations.
	budget := journalNodes - 2 - len(v.Sections[0].Items) - 3
	open := -1
	for i := st.Start; i < end; i++ {
		c := cs[i]
		anchor := c.lineKeys[0]
		key := "c" + anchor
		action := &wire.Action{ID: "chapter", Values: map[string]string{"chapter": anchor}}
		if st.Chapter == anchor {
			action.ID = "collapse"
			open = i
		}
		row := wire.Component{Key: key + "-topic", Type: "row", Title: c.title, Subtitle: fmt.Sprintf("%s · %d 条原文", gatewayChapterSpan(c, z), len(c.lineKeys)), Action: action}
		sec := wire.Section{Key: key, Items: []wire.Component{row}}
		text := "本章无可用安全摘要，原文见逐句原文。"
		if c.summary != nil {
			text = c.summary.text
		}
		sec.Items = append(sec.Items, gatewayText(key+"-summary", text)...)
		budget -= 1 + len(sec.Items)
		v.Sections = append(v.Sections, sec)
	}
	if st.Chapter != "" {
		if open < 0 {
			return invalidPage()
		}
		ids := cs[open].lineKeys
		lines := make([]line, 0, len(ids))
		for _, x := range g.Lines {
			if x.Key == ids[len(lines)] {
				lines = append(lines, x)
				if len(lines) == len(ids) {
					break
				}
			}
		}
		if len(lines) != len(ids) {
			return invalidPage()
		}
		sec := &v.Sections[1+open-st.Start]
		if err := inlineLines(sec, lines, z, st, budget); err != nil {
			return err
		}
		sec.Footer = ""
	}
	if end < stop && !st.Expanded {
		growAtEnd(v, "章节")
	} else if end < len(cs) {
		tail := readerState{Day: st.Day, Key: st.Key, Mode: "chapters", Start: end}
		link := wire.Component{Type: "row", Key: "chapter-continue", Title: stamp(cs[end].at, z) + " 起的章节", Action: nav("interval", "章节", tail)}
		v.Sections = append(v.Sections, wire.Section{Key: "chapter-tail", Items: []wire.Component{link}})
	} else {
		v.Sections[len(v.Sections)-1].Footer = "章节与摘要由模型按原文划分，可能有误；点击章节可展开对应原文。"
	}
	return nil
}
