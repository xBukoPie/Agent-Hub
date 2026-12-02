package usageledger

import (
	"testing"
	"time"
)

func TestModelPerformanceUsesOnlyCompletedChatOutcomes(t *testing.T) {
	ledger := New()
	now := time.Now().UTC()
	records := []Record{
		{ID:"estimate", OccurredAt:now, ProviderID:"p1", ModelID:"m1", Operation:"chat", Source:SourceEstimate, Requests:1},
		{ID:"success", SupersedesID:"estimate", OccurredAt:now.Add(time.Millisecond), ProviderID:"p1", ModelID:"m1", Operation:"chat", Source:SourceActual, Requests:1, Outcome:OutcomeSuccess, LatencyMillis:120},
		{ID:"failure", OccurredAt:now.Add(2*time.Millisecond), ProviderID:"p1", ModelID:"m1", Operation:"chat", Source:SourceActual, Requests:1, Outcome:OutcomeFailure, LatencyMillis:280},
		{ID:"model-test", OccurredAt:now.Add(3*time.Millisecond), ProviderID:"p1", ModelID:"m2", Operation:"model-test", Source:SourceActual, Requests:1, Outcome:OutcomeSuccess, LatencyMillis:20},
		{ID:"legacy", OccurredAt:now.Add(4*time.Millisecond), ProviderID:"p2", ModelID:"m3", Operation:"chat", Source:SourceActual, Requests:1},
	}
	for _, record := range records {
		if err := ledger.Append(record); err != nil { t.Fatalf("Append(%s): %v", record.ID, err) }
	}
	got, err := ledger.ModelPerformance(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if len(got) != 1 { t.Fatalf("performance entries = %#v; want only one observed chat model", got) }
	p := got[0]
	if p.ProviderID != "p1" || p.ModelID != "m1" || p.Requests != 2 || p.Successes != 1 || p.Failures != 1 {
		t.Fatalf("performance counts = %#v", p)
	}
	if p.Reliability != 0.5 { t.Fatalf("reliability = %v, want 0.5", p.Reliability) }
	if p.AverageLatencyMillis != 200 { t.Fatalf("average latency = %v, want 200", p.AverageLatencyMillis) }
}

func TestRecordRejectsInvalidOutcomeAndLatency(t *testing.T) {
	now := time.Now().UTC()
	base := Record{ID:"r", OccurredAt:now, ProviderID:"p", ModelID:"m", Operation:"chat", Source:SourceActual}
	for _, record := range []Record{
		func() Record { r:=base; r.Outcome="maybe"; return r }(),
		func() Record { r:=base; r.Outcome=OutcomeSuccess; r.LatencyMillis=-1; return r }(),
		func() Record { r:=base; r.Source=SourceEstimate; r.Outcome=OutcomeSuccess; return r }(),
	} {
		if err:=record.Validate(); err==nil { t.Fatalf("Validate(%#v) expected error", record) }
	}
}
