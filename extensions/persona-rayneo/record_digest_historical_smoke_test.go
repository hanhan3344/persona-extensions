package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// This is an opt-in offline smoke test. It reads committed local gateway-v1
// files only and never calls the model or writes plugin state.
func TestRecordDigestHistoricalFallbackGatewayV1Smoke(t *testing.T) {
	root := os.Getenv("RAYNEO_GATEWAY_V1")
	if root == "" {
		root = "/Users/s1rhan/.persona/extensions/data/persona-rayneo/gateway-v1"
	}
	files, err := filepath.Glob(filepath.Join(root, "*.json"))
	if err != nil || len(files) == 0 {
		t.Skip("local gateway-v1 data is unavailable")
	}
	loc := time.FixedZone("Asia/Singapore", 8*60*60)
	bySession := map[string][]digestLine{}
	for _, path := range files {
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var record gatewayRecord
		if err := json.Unmarshal(contents, &record); err != nil {
			t.Fatal(err)
		}
		for _, clip := range record.Clips {
			row := clip.Row
			if time.UnixMilli(row.At).In(loc).Format(time.DateOnly) != "2026-12-19" {
				continue
			}
			bySession[row.Session] = append(bySession[row.Session], digestLine{ID: row.Key, Text: row.Text, At: row.At, End: row.End})
		}
	}
	if len(bySession) != 7 {
		t.Fatalf("expected 7 Dec 19 Sessions, got %d", len(bySession))
	}
	for session, lines := range bySession {
		sort.Slice(lines, func(i, j int) bool { return lines[i].At < lines[j].At })
		digest, ok := recordDigestHistoricalFallback(lines)
		if !ok {
			t.Fatalf("fallback failed for Session %s (%d Clips)", session, len(lines))
		}
		if strings.Contains(digest.Summary.Text, "这段智记共") || strings.Contains(digest.Summary.Text, "按时间分段整理") {
			t.Fatalf("fixed fallback summary survived for Session %s: %q", session, digest.Summary.Text)
		}
		if digest.Title == recordDigestLocalClip(lines[0].Text, 28) {
			t.Fatalf("first Clip became title for Session %s: %q", session, digest.Title)
		}
		if len(lines) > 96 && len(digest.Chapters) < 2 {
			t.Fatalf("long Session %s has no semantic chapter split: %d chapters", session, len(digest.Chapters))
		}
		t.Logf("Session %s: %d Clips, %d chapters, title=%q", session, len(lines), len(digest.Chapters), digest.Title)
		displayLines, ok := recordDigestSafeDisplayLines(lines)
		if !ok {
			t.Fatalf("safe display filtering failed for Session %s", session)
		}
		lineIndex := make(map[string]int, len(displayLines))
		for i, line := range displayLines {
			lineIndex[line.ID] = i
		}
		next := 0
		for _, chapter := range digest.Chapters {
			start, startOK := lineIndex[chapter.StartID]
			end, endOK := lineIndex[chapter.EndID]
			if !startOK || !endOK || start != next || end < start || len(chapter.Evidence) == 0 {
				t.Fatalf("invalid chapter coverage for Session %s: %+v next=%d", session, chapter, next)
			}
			for _, id := range chapter.Evidence {
				if _, ok := lineIndex[id]; !ok {
					t.Fatalf("chapter evidence %s is not a real Clip in Session %s", id, session)
				}
			}
			next = end + 1
		}
		if next != len(displayLines) {
			t.Fatalf("chapter coverage stopped at %d/%d for Session %s", next, len(displayLines), session)
		}
	}
}
