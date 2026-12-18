package frpc

import (
	"sync"
	"time"

	"frpc-go/internal/provider"
)

type logStore struct {
	mu          sync.Mutex
	allLogs     []provider.LogEntry
	generalLogs []provider.LogEntry
	tunnelLogs  map[string][]provider.LogEntry
	nextSeq     int64
}

func newLogStore() *logStore {
	return &logStore{
		tunnelLogs: make(map[string][]provider.LogEntry),
		nextSeq:    1,
	}
}

func (s *logStore) append(stream, text string, processOutput bool, tunnels []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := provider.LogEntry{
		Seq:    s.nextSeq,
		Time:   time.Now().UTC(),
		Stream: stream,
		Text:   text,
	}
	s.nextSeq++
	s.allLogs = appendBoundedLog(s.allLogs, entry)
	if !processOutput || len(tunnels) == 0 {
		s.generalLogs = appendBoundedLog(s.generalLogs, entry)
		return
	}
	if s.tunnelLogs == nil {
		s.tunnelLogs = make(map[string][]provider.LogEntry)
	}
	for _, name := range tunnels {
		s.tunnelLogs[name] = appendBoundedLog(s.tunnelLogs[name], entry)
	}
}

func (s *logStore) logs(query provider.LogQuery) provider.LogPage {
	s.mu.Lock()
	defer s.mu.Unlock()

	after := query.After
	if after < 0 {
		after = 0
	}
	if after >= s.nextSeq {
		after = 0
	}

	counts := make(map[string]int, len(s.tunnelLogs)+1)
	if len(s.generalLogs) > 0 {
		counts[""] = len(s.generalLogs)
	}
	for name, entries := range s.tunnelLogs {
		if len(entries) > 0 {
			counts[name] = len(entries)
		}
	}

	source := s.allLogs
	if query.General {
		source = s.generalLogs
	} else if query.Tunnel != "" {
		source = s.tunnelLogs[query.Tunnel]
	}

	entries := make([]provider.LogEntry, 0)
	for _, entry := range source {
		if entry.Seq <= after {
			continue
		}
		entries = append(entries, entry)
	}
	nextCursor := after
	if len(entries) > 0 {
		nextCursor = entries[len(entries)-1].Seq
	}
	dropped := len(source) > 0 && source[0].Seq > after+1
	return provider.LogPage{
		Entries:    entries,
		NextCursor: nextCursor,
		Dropped:    dropped,
		Counts:     counts,
	}
}

func (s *logStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allLogs = nil
	s.generalLogs = nil
	s.tunnelLogs = make(map[string][]provider.LogEntry)
}

func appendBoundedLog(entries []provider.LogEntry, entry provider.LogEntry) []provider.LogEntry {
	entries = append(entries, entry)
	if len(entries) > maxLogEntries {
		entries = append([]provider.LogEntry(nil), entries[len(entries)-maxLogEntries:]...)
	}
	return entries
}
