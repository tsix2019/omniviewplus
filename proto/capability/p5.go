package capability

// LogsJournal is declared by agents that may stream the systemd journal
// (journalctl present, journal readable and OVP_SYSTEM_LOGS enabled).
const LogsJournal = "logs.journal"
