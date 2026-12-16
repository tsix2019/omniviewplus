package capability

import "testing"

func TestLogsJournal(t *testing.T) {
	if LogsJournal != "logs.journal" {
		t.Fatalf("LogsJournal = %q", LogsJournal)
	}
	if !Has([]string{LogsContainer, LogsJournal}, LogsJournal) {
		t.Fatal("Has does not find logs.journal")
	}
}
