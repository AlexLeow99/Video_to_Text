package web

import (
	"testing"

	"summavox/internal/store"
)

func TestResolveSummaryUpdateKeepsCustomDescriptions(t *testing.T) {
	ai := &store.Upload{Summarize: "AI overview", SummaryCustom: false}
	custom := &store.Upload{Summarize: "My own intro", SummaryCustom: true}

	cases := []struct {
		name          string
		record        *store.Upload
		hadTranscript bool
		hasTranscript bool
		posted        string
		present       bool
		wantSummary   string
		wantCustom    bool
	}{
		{"unchanged AI with transcript", ai, true, true, "AI overview", true, "AI overview", false},
		{"edited AI becomes custom", ai, true, true, "Edited overview", true, "Edited overview", true},
		{"custom without transcript survives", custom, true, false, "My own intro", true, "My own intro", true},
		{"custom without transcript can be cleared", custom, true, false, "", true, "", false},
		{"unchanged legacy AI without transcript is cleared", ai, false, false, "AI overview", true, "", false},
		{"new custom text without transcript is kept", ai, false, false, "Owner notes", true, "Owner notes", true},
		{"legacy AI guess is cleared when captions are added", ai, false, true, "AI overview", true, "", false},
		{"CRLF textarea value still counts as an unchanged legacy guess", ai, false, true, "AI overview\r\n", true, "", false},
		{"owner text typed while adding captions is kept", ai, false, true, "Owner notes", true, "Owner notes", true},
		{"custom description survives adding captions", custom, false, true, "My own intro", true, "My own intro", true},
		{"AI summary cleared when captions are removed", ai, true, false, "AI overview", true, "", false},
		{"custom description survives removed captions", custom, true, false, "My own intro", true, "My own intro", true},
		{"missing form field keeps custom", custom, true, true, "", false, "My own intro", true},
		{"missing form field clears legacy AI when captions were added", ai, false, true, "", false, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotSummary, gotCustom := resolveSummaryUpdate(tc.record, tc.hadTranscript, tc.hasTranscript, tc.posted, tc.present)
			if gotSummary != tc.wantSummary || gotCustom != tc.wantCustom {
				t.Fatalf("resolveSummaryUpdate = (%q, %v), want (%q, %v)", gotSummary, gotCustom, tc.wantSummary, tc.wantCustom)
			}
		})
	}
}
