package reflector

import (
	"path/filepath"
	"testing"

	"paheli/internal/schema"
)

func TestComputeTelemetryOnSamplePuzzle(t *testing.T) {
	p, err := schema.LoadPuzzle(filepath.Join("..", "..", "sample_puzzle.json"))
	if err != nil {
		t.Fatalf("load sample puzzle: %v", err)
	}

	tel := ComputeTelemetry(p)
	if tel.Loss != 0 {
		t.Fatalf("expected loss 0 on sample puzzle (5,6,5), got %d", tel.Loss)
	}
	if tel.GaveUpCount != 1 {
		t.Fatalf("expected gave_up_count 1 (sports_fan), got %d", tel.GaveUpCount)
	}
	if len(tel.Personas) != 3 {
		t.Fatalf("expected 3 personas, got %d", len(tel.Personas))
	}
	if tel.ByTopic["sports"].Words != 2 || tel.ByTopic["entertainment"].Words != 4 {
		t.Fatalf("unexpected topic metrics: %+v", tel.ByTopic)
	}
	if tel.HeadlineSolveRate <= 0 {
		t.Fatalf("expected positive headline solve rate, got %.2f", tel.HeadlineSolveRate)
	}
}

func TestTargetDeltaAndHelpers(t *testing.T) {
	if targetDelta(3) != -2 || targetDelta(5) != 0 || targetDelta(6) != 0 || targetDelta(8) != 2 {
		t.Fatal("unexpected targetDelta values")
	}
	if ratio(0, 0) != 0 || ratio(1, 2) != 0.5 {
		t.Fatal("unexpected ratio values")
	}
}
