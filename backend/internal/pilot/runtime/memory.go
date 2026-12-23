package runtime

import (
	"container/heap"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	// Keep the same width as lease_ for the existing wire format and ID limits.
	embeddedLeasePrefix                 = "embed_"
	maxStickyCleanupPerOperation        = 256
	maxLeaseMetadataCleanupPerOperation = 256
	maxLeaseMetadataTombstones          = 100_000
	leaseMetadataRetentionMS            = int64((24 * time.Hour) / time.Millisecond)
)

type LeaseResult struct {
	Acquired bool
	LeaseID  string
}

type LeaseMetadata struct {
	SelectionReason string
}

type LeaseReleaseResult struct {
	Found bool
	// Active distinguishes a lease that was still live when released from a
	// retained tombstone (or a lease that had just expired). Found remains true
	// for tombstones so callers can keep audit metadata, but stale reports must
	// never mutate health or sticky bindings. The HTTP layer may still retain a
	// retry-guard entry to prevent a late report from bypassing the request's
	// attempt budget.
	Active   bool
	Metadata LeaseMetadata
}

type StickyState struct {
	AccountID   string
	UpdatedAtMS int64
}

type MemoryStore struct {
	leasePrefix             string
	mu                      sync.Mutex
	now                     func() int64
	leases                  map[string]leaseRecord
	inflight                map[string]int
	leaseMetadataTombstones map[string]leaseMetadataTombstone
	leaseMetadataExpiry     leaseMetadataExpiryHeap
	leaseMetadataLimit      int
	stickies                map[string]stickyRecord
	stickyExpiry            stickyExpiryHeap
	nextCleanupMS           int64
	leaseSequence           uint64
}

type leaseRecord struct {
	accountID           string
	expiresAtMS         int64
	metadataExpiresAtMS int64
	metadata            LeaseMetadata
}

type leaseMetadataTombstone struct {
	metadata    LeaseMetadata
	expiresAtMS int64
	expiry      *leaseMetadataExpiryEntry
}

type leaseMetadataExpiryEntry struct {
	leaseID     string
	expiresAtMS int64
	index       int
}

type stickyRecord struct {
	accountID   string
	updatedAtMS int64
	expiresAtMS int64
	expiry      *stickyExpiryEntry
}

type stickyExpiryEntry struct {
	key         string
	expiresAtMS int64
	index       int
}

type stickyExpiryHeap []*stickyExpiryEntry

type leaseMetadataExpiryHeap []*leaseMetadataExpiryEntry

func (h leaseMetadataExpiryHeap) Len() int { return len(h) }
func (h leaseMetadataExpiryHeap) Less(i, j int) bool {
	return h[i].expiresAtMS < h[j].expiresAtMS
}
func (h leaseMetadataExpiryHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}
func (h *leaseMetadataExpiryHeap) Push(value any) {
	entry, ok := value.(*leaseMetadataExpiryEntry)
	if !ok || entry == nil {
		panic("pilot: invalid lease metadata expiry entry")
	}
	entry.index = len(*h)
	*h = append(*h, entry)
}
func (h *leaseMetadataExpiryHeap) Pop() any {
	old := *h
	entry := old[len(old)-1]
	old[len(old)-1] = nil
	entry.index = -1
	*h = old[:len(old)-1]
	return entry
}

func (h stickyExpiryHeap) Len() int { return len(h) }
func (h stickyExpiryHeap) Less(i, j int) bool {
	return h[i].expiresAtMS < h[j].expiresAtMS
}
func (h stickyExpiryHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}
func (h *stickyExpiryHeap) Push(value any) {
	entry, ok := value.(*stickyExpiryEntry)
	if !ok || entry == nil {
		panic("pilot: invalid sticky expiry entry")
	}
	entry.index = len(*h)
	*h = append(*h, entry)
}
func (h *stickyExpiryHeap) Pop() any {
	old := *h
	entry := old[len(old)-1]
	old[len(old)-1] = nil
	entry.index = -1
	*h = old[:len(old)-1]
	return entry
}

type Option func(*MemoryStore)

func WithEmbeddedLeases() Option {
	return func(store *MemoryStore) { store.leasePrefix = embeddedLeasePrefix }
}

func IsEmbeddedLease(id string) bool {
	return strings.HasPrefix(strings.TrimSpace(id), embeddedLeasePrefix)
}

func WithNow(now func() int64) Option {
	return func(store *MemoryStore) {
		store.now = now
	}
}

func NewMemoryStore(options ...Option) *MemoryStore {
	store := &MemoryStore{
		leasePrefix:             "lease_",
		now:                     func() int64 { return time.Now().UnixMilli() },
		leases:                  map[string]leaseRecord{},
		inflight:                map[string]int{},
		leaseMetadataTombstones: map[string]leaseMetadataTombstone{},
		leaseMetadataLimit:      maxLeaseMetadataTombstones,
		stickies:                map[string]stickyRecord{},
	}
	for _, option := range options {
		option(store)
	}
	return store
}

func (s *MemoryStore) AcquireLease(accountID, requestID string, maxConcurrency int, ttlMS int64, metadata LeaseMetadata) LeaseResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupExpiredLeasesLocked()

	if maxConcurrency <= 0 || s.inflight[accountID] >= maxConcurrency {
		return LeaseResult{Acquired: false}
	}
	now := s.now()
	s.cleanupExpiredLeaseMetadataLocked(now, maxLeaseMetadataCleanupPerOperation)
	s.leaseSequence++
	leaseID := fmt.Sprintf("%s%s_%s_%d_%d", s.leasePrefix, sanitize(requestID), sanitize(accountID), now, s.leaseSequence)
	expiresAtMS := now + ttlMS
	s.leases[leaseID] = leaseRecord{
		accountID:           accountID,
		expiresAtMS:         expiresAtMS,
		metadataExpiresAtMS: expiresAtMS + leaseMetadataRetentionMS,
		metadata:            metadata,
	}
	s.inflight[accountID]++
	return LeaseResult{Acquired: true, LeaseID: leaseID}
}

func (s *MemoryStore) ReleaseLease(leaseID string) LeaseReleaseResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanupExpiredLeaseMetadataLocked(now, maxLeaseMetadataCleanupPerOperation)
	if lease, ok := s.leases[leaseID]; ok {
		delete(s.leases, leaseID)
		s.decrementInflightLocked(lease.accountID)
		if lease.expiresAtMS <= now {
			s.rememberExpiredLeaseMetadataLocked(leaseID, lease, now)
			return LeaseReleaseResult{Found: true, Active: false, Metadata: lease.metadata}
		}
		return LeaseReleaseResult{Found: true, Active: true, Metadata: lease.metadata}
	}
	if tombstone, ok := s.leaseMetadataTombstones[leaseID]; ok {
		s.deleteLeaseMetadataTombstoneLocked(leaseID, tombstone)
		if tombstone.expiresAtMS > now {
			// Return retained audit metadata, but explicitly mark the already-expired
			// lease inactive so late reports cannot affect dispatch state.
			return LeaseReleaseResult{Found: true, Active: false, Metadata: tombstone.metadata}
		}
	}
	return LeaseReleaseResult{}
}

func (s *MemoryStore) Inflight(accountID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupExpiredLeasesLocked()
	return s.inflight[accountID]
}

func (s *MemoryStore) SetSticky(key, accountID string, ttlMS int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanupExpiredStickiesLocked(now, maxStickyCleanupPerOperation)
	expiresAtMS := now + ttlMS
	if current, ok := s.stickies[key]; ok && current.expiry != nil {
		current.accountID = accountID
		current.updatedAtMS = now
		current.expiresAtMS = expiresAtMS
		current.expiry.expiresAtMS = expiresAtMS
		heap.Fix(&s.stickyExpiry, current.expiry.index)
		s.stickies[key] = current
		return
	}
	expiry := &stickyExpiryEntry{key: key, expiresAtMS: expiresAtMS}
	heap.Push(&s.stickyExpiry, expiry)
	s.stickies[key] = stickyRecord{
		accountID: accountID, updatedAtMS: now, expiresAtMS: expiresAtMS, expiry: expiry,
	}
}

func (s *MemoryStore) DeleteSticky(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.stickies[key]; ok {
		delete(s.stickies, key)
		if current.expiry != nil && current.expiry.index >= 0 {
			heap.Remove(&s.stickyExpiry, current.expiry.index)
		}
	}
}

func (s *MemoryStore) GetSticky(key string) (StickyState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanupExpiredStickiesLocked(now, maxStickyCleanupPerOperation)
	sticky, ok := s.stickies[key]
	if !ok {
		return StickyState{}, false
	}
	if sticky.expiresAtMS <= now {
		delete(s.stickies, key)
		if sticky.expiry != nil && sticky.expiry.index >= 0 {
			heap.Remove(&s.stickyExpiry, sticky.expiry.index)
		}
		return StickyState{}, false
	}
	return StickyState{AccountID: sticky.accountID, UpdatedAtMS: sticky.updatedAtMS}, true
}

func (s *MemoryStore) cleanupExpiredStickiesLocked(now int64, limit int) {
	for removed := 0; removed < limit && len(s.stickyExpiry) > 0; removed++ {
		entry := s.stickyExpiry[0]
		if entry.expiresAtMS > now {
			return
		}
		heap.Pop(&s.stickyExpiry)
		if current, ok := s.stickies[entry.key]; ok && current.expiry == entry {
			delete(s.stickies, entry.key)
		}
	}
}

func (s *MemoryStore) cleanupExpiredLeasesLocked() {
	now := s.now()
	if now < s.nextCleanupMS {
		return
	}
	s.nextCleanupMS = now + 1000
	for leaseID, lease := range s.leases {
		if lease.expiresAtMS <= now {
			delete(s.leases, leaseID)
			s.decrementInflightLocked(lease.accountID)
			s.rememberExpiredLeaseMetadataLocked(leaseID, lease, now)
		}
	}
}

func (s *MemoryStore) rememberExpiredLeaseMetadataLocked(leaseID string, lease leaseRecord, now int64) {
	if lease.metadata.SelectionReason == "" || lease.metadataExpiresAtMS <= now {
		return
	}
	s.cleanupExpiredLeaseMetadataLocked(now, maxLeaseMetadataCleanupPerOperation)
	for len(s.leaseMetadataTombstones) >= s.leaseMetadataLimit && len(s.leaseMetadataExpiry) > 0 {
		s.deleteOldestLeaseMetadataLocked()
	}
	expiry := &leaseMetadataExpiryEntry{leaseID: leaseID, expiresAtMS: lease.metadataExpiresAtMS}
	heap.Push(&s.leaseMetadataExpiry, expiry)
	s.leaseMetadataTombstones[leaseID] = leaseMetadataTombstone{
		metadata: lease.metadata, expiresAtMS: lease.metadataExpiresAtMS, expiry: expiry,
	}
}

func (s *MemoryStore) cleanupExpiredLeaseMetadataLocked(now int64, limit int) {
	for removed := 0; removed < limit && len(s.leaseMetadataExpiry) > 0; removed++ {
		if s.leaseMetadataExpiry[0].expiresAtMS > now {
			return
		}
		s.deleteOldestLeaseMetadataLocked()
	}
}

func (s *MemoryStore) deleteOldestLeaseMetadataLocked() {
	entry := s.leaseMetadataExpiry[0]
	heap.Pop(&s.leaseMetadataExpiry)
	if current, ok := s.leaseMetadataTombstones[entry.leaseID]; ok && current.expiry == entry {
		delete(s.leaseMetadataTombstones, entry.leaseID)
	}
}

func (s *MemoryStore) deleteLeaseMetadataTombstoneLocked(leaseID string, tombstone leaseMetadataTombstone) {
	delete(s.leaseMetadataTombstones, leaseID)
	if tombstone.expiry != nil && tombstone.expiry.index >= 0 {
		heap.Remove(&s.leaseMetadataExpiry, tombstone.expiry.index)
	}
}

func (s *MemoryStore) decrementInflightLocked(accountID string) {
	if s.inflight[accountID] <= 1 {
		delete(s.inflight, accountID)
		return
	}
	s.inflight[accountID]--
}

func sanitize(value string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, value)
}
