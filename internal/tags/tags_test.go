package tags

import (
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeListCleansDeduplicatesAndCaps(t *testing.T) {
	got := NormalizeList([]string{"#Music", " music ", "Pump♂It", "C++", "a,b，c；d", "", "#"})
	want := []string{"Music", "Pump♂It", "C++", "a", "b", "c", "d"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeList = %#v, want %#v", got, want)
	}
	long := NormalizeList([]string{strings.Repeat("长", 50)})
	if len([]rune(long[0])) != MaxLength {
		t.Fatalf("long tag not truncated: %d runes", len([]rune(long[0])))
	}
	many := make([]string, 0, MaxCount+5)
	for i := 0; i < MaxCount+5; i++ {
		many = append(many, "tag"+string(rune('a'+i%26))+string(rune('0'+i/26)))
	}
	if len(NormalizeList(many)) != MaxCount {
		t.Fatalf("tag count was not capped at %d", MaxCount)
	}
}

func TestEncodeParseStoredRoundTrip(t *testing.T) {
	list := []string{"雨鸦", "PumpIt", "Music Video"}
	raw := Encode(list)
	if !strings.HasPrefix(raw, "[") {
		t.Fatalf("Encode should write JSON, got %q", raw)
	}
	if got := ParseStored(raw); !reflect.DeepEqual(got, list) {
		t.Fatalf("round trip = %#v", got)
	}
	if got := ParseStored("legacy-one, legacy-two\nlegacy-three"); !reflect.DeepEqual(got, []string{"legacy-one", "legacy-two", "legacy-three"}) {
		t.Fatalf("legacy stored tags = %#v", got)
	}
	if got := ParseStored(""); len(got) != 0 {
		t.Fatalf("empty stored tags = %#v", got)
	}
}

func TestParseAITextAcceptsJSONFencesAndBullets(t *testing.T) {
	cases := []string{
		`["Music Video", "#PumpIt", "vocal performance", "music video"]`,
		"```json\n[\"Music Video\", \"PumpIt\"]\n```",
	}
	for i, raw := range cases {
		got := ParseAI(raw)
		if len(got) == 0 || got[0] != "Music Video" {
			t.Fatalf("case %d: %#v", i, got)
		}
	}
	bullets := ParseAI("- Music Video\n- #PumpIt\n- vocal performance\n- PumpIt")
	want := []string{"Music Video", "PumpIt", "vocal performance"}
	if !reflect.DeepEqual(bullets, want) {
		t.Fatalf("bullets = %#v, want %#v", bullets, want)
	}
	if got := ParseAI(""); len(got) != 0 {
		t.Fatalf("empty AI reply produced %#v", got)
	}
}
