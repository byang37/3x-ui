package mieru

import (
	"net"
	"sort"
	"sync"
)

type TrafficDelta struct {
	InboundID int
	Tag       string
	Email     string
	Up        int64
	Down      int64
}

type trafficKey struct {
	inboundID int
	email     string
}

type trafficBucket struct {
	mu       sync.Mutex
	tag      string
	up       int64
	down     int64
	sessions map[*SessionCounter]net.Conn
}

type TrafficStore struct {
	mu      sync.Mutex
	buckets map[trafficKey]*trafficBucket
}

type SessionCounter struct {
	bucket *trafficBucket
	conn   net.Conn
	once   sync.Once
}

func NewTrafficStore() *TrafficStore {
	return &TrafficStore{buckets: make(map[trafficKey]*trafficBucket)}
}

func (s *TrafficStore) Begin(inboundID int, tag, email string, conn net.Conn) *SessionCounter {
	key := trafficKey{inboundID: inboundID, email: email}
	s.mu.Lock()
	bucket := s.buckets[key]
	if bucket == nil {
		bucket = &trafficBucket{tag: tag, sessions: make(map[*SessionCounter]net.Conn)}
		s.buckets[key] = bucket
	}
	s.mu.Unlock()

	session := &SessionCounter{bucket: bucket, conn: conn}
	bucket.mu.Lock()
	bucket.tag = tag
	bucket.sessions[session] = conn
	bucket.mu.Unlock()
	return session
}

func (s *TrafficStore) Collect() ([]TrafficDelta, []string) {
	s.mu.Lock()
	type entry struct {
		key    trafficKey
		bucket *trafficBucket
	}
	entries := make([]entry, 0, len(s.buckets))
	for key, bucket := range s.buckets {
		entries = append(entries, entry{key: key, bucket: bucket})
	}
	s.mu.Unlock()
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].key.inboundID != entries[j].key.inboundID {
			return entries[i].key.inboundID < entries[j].key.inboundID
		}
		return entries[i].key.email < entries[j].key.email
	})

	deltas := make([]TrafficDelta, 0, len(entries))
	onlineSet := make(map[string]struct{})
	for _, item := range entries {
		item.bucket.mu.Lock()
		up, down := item.bucket.up, item.bucket.down
		item.bucket.up, item.bucket.down = 0, 0
		tag := item.bucket.tag
		active := len(item.bucket.sessions) > 0
		item.bucket.mu.Unlock()
		if up != 0 || down != 0 {
			deltas = append(deltas, TrafficDelta{
				InboundID: item.key.inboundID,
				Tag:       tag,
				Email:     item.key.email,
				Up:        up,
				Down:      down,
			})
		}
		if active {
			onlineSet[item.key.email] = struct{}{}
		}
	}
	online := make([]string, 0, len(onlineSet))
	for email := range onlineSet {
		online = append(online, email)
	}
	sort.Strings(online)
	return deltas, online
}

func (s *TrafficStore) ResetClient(inboundID int, email string) {
	s.reset(func(key trafficKey) bool { return key.inboundID == inboundID && key.email == email })
}

func (s *TrafficStore) ResetInbound(inboundID int) {
	s.reset(func(key trafficKey) bool { return key.inboundID == inboundID })
}

func (s *TrafficStore) ResetAll() {
	s.reset(func(trafficKey) bool { return true })
}

func (s *TrafficStore) CloseClient(inboundID int, email string) {
	s.closeMatching(func(key trafficKey) bool { return key.inboundID == inboundID && key.email == email })
}

func (s *TrafficStore) CloseInbound(inboundID int) {
	s.closeMatching(func(key trafficKey) bool { return key.inboundID == inboundID })
}

func (s *TrafficStore) reset(match func(trafficKey) bool) {
	s.mu.Lock()
	for key, bucket := range s.buckets {
		if !match(key) {
			continue
		}
		bucket.mu.Lock()
		bucket.up, bucket.down = 0, 0
		bucket.mu.Unlock()
	}
	s.mu.Unlock()
}

func (s *TrafficStore) closeMatching(match func(trafficKey) bool) {
	s.mu.Lock()
	connections := make([]net.Conn, 0)
	for key, bucket := range s.buckets {
		if !match(key) {
			continue
		}
		bucket.mu.Lock()
		for _, conn := range bucket.sessions {
			if conn != nil {
				connections = append(connections, conn)
			}
		}
		bucket.mu.Unlock()
	}
	s.mu.Unlock()
	for _, conn := range connections {
		_ = conn.Close()
	}
}

func (s *SessionCounter) AddUpload(bytes int64) {
	if bytes <= 0 {
		return
	}
	s.bucket.mu.Lock()
	s.bucket.up += bytes
	s.bucket.mu.Unlock()
}

func (s *SessionCounter) AddDownload(bytes int64) {
	if bytes <= 0 {
		return
	}
	s.bucket.mu.Lock()
	s.bucket.down += bytes
	s.bucket.mu.Unlock()
}

func (s *SessionCounter) Close() {
	s.once.Do(func() {
		s.bucket.mu.Lock()
		delete(s.bucket.sessions, s)
		s.bucket.mu.Unlock()
	})
}
