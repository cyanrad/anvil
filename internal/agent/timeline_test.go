package agent

import "testing"

func TestTimelineCheckpointDuringOpenBlock(t *testing.T) {
	tl := newTimeline()
	id := tl.appendDelta("text", 1, "hi")
	early := tl.snapshot()
	if tl.appendDelta("text", 1, " 🌍") != id {
		t.Fatal("checkpoint split a live block")
	}
	tl.appendDelta("thinking", 1, "plan")
	tl.appendDelta("thinking", 2, "next")
	tl.breakBlock()
	tl.appendDelta("thinking", 2, "more")
	tl.upsertTool(ToolCall{StepIndex: 3, Name: "read"})
	tl.appendDelta("text", 3, "done")
	tl.ensureText("do not duplicate")
	if len(early) != 1 || early[0].Text != "hi" || early[0].ID != id {
		t.Fatalf("checkpoint changed: %+v", early)
	}
	got := tl.finish()
	want := []string{"hi 🌍", "plan", "next", "more", "", "done"}
	if len(got) != len(want) {
		t.Fatalf("unexpected timeline: %+v", got)
	}
	for i, text := range want {
		if got[i].Text != text {
			t.Errorf("part %d: got %q, want %q", i, got[i].Text, text)
		}
	}
}

func BenchmarkTimelineAppend(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tl := newTimeline()
		for j := 0; j < 1024; j++ {
			tl.appendDelta("text", 1, "0123456789abcdef")
		}
		if got := tl.finish(); len(got) != 1 || len(got[0].Text) != 16384 {
			b.Fatal("incomplete text")
		}
	}
}
