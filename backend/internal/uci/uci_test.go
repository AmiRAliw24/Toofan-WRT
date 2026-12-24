package uci

import "testing"

func TestBatchRefusesLineBreaks(t *testing.T) {
	if err := NewBatch().Set("wireless.x.ssid", "home\ncommit network").Commit(); err == nil {
		t.Fatal("a newline would add a command to uci batch")
	}
	if err := NewBatch().Set("wireless.x.key", "pass\rword").Commit(); err == nil {
		t.Fatal("carriage return accepted")
	}
}
